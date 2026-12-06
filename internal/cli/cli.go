// Package cli implements the tscnlint command line.
package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mobiuscode-com/tscnlint/internal/config"
	"github.com/mobiuscode-com/tscnlint/internal/fix"
	"github.com/mobiuscode-com/tscnlint/internal/gitfiles"
	"github.com/mobiuscode-com/tscnlint/internal/model"
	"github.com/mobiuscode-com/tscnlint/internal/project"
	"github.com/mobiuscode-com/tscnlint/internal/report"
	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

// Version is set at build time.
var Version = "dev"

// Exit codes.
const (
	ExitOK       = 0
	ExitFindings = 1
	ExitUsage    = 2
	ExitInternal = 3
)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// Main runs the CLI and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) (code int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(stderr, "tscnlint: internal error: %v\n%s", r, debug.Stack())
			code = ExitInternal
		}
	}()
	code, err := run(args, stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tscnlint: %v\n", err)
		if _, ok := err.(usageError); ok {
			return ExitUsage
		}
		return ExitInternal
	}
	return code
}

type options struct {
	root       string
	configPath string
	format     string
	enable     string
	disable    string
	strict     bool
	verbose    bool
	listRules  bool
	version    bool
	staged     bool
	fix        bool
	dryRun     bool
	changed    changedFlag
	paths      []string
}

// changedFlag implements `--changed[=REF]`.
type changedFlag struct {
	set bool
	ref string
}

func (c *changedFlag) String() string   { return c.ref }
func (c *changedFlag) IsBoolFlag() bool { return true }
func (c *changedFlag) Set(v string) error {
	c.set = true
	if v == "true" || v == "" {
		v = "HEAD"
	}
	c.ref = v
	return nil
}

// valueFlags take a separate value argument.
var valueFlags = map[string]bool{"root": true, "config": true, "format": true, "enable": true, "disable": true}

func run(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) > 0 && args[0] == "hooks" {
		return runHooks(args[1:], stdout, stderr)
	}
	var o options
	fs := flag.NewFlagSet("tscnlint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.root, "root", "", "project root (default: nearest dir with project.godot)")
	fs.StringVar(&o.configPath, "config", "", "config file (default: <root>/.tscnlint.yaml if present)")
	fs.StringVar(&o.format, "format", "", "output format: text, json, github, sarif or gitlab (default text; github when GITHUB_ACTIONS=true)")
	fs.StringVar(&o.enable, "enable", "", "comma-separated rule ids or names to enable")
	fs.StringVar(&o.disable, "disable", "", "comma-separated rule ids or names to disable")
	fs.BoolVar(&o.strict, "strict", false, "warnings fail the run too")
	fs.BoolVar(&o.verbose, "v", false, "also print info findings and timing")
	fs.BoolVar(&o.verbose, "verbose", false, "also print info findings and timing")
	fs.BoolVar(&o.listRules, "list-rules", false, "print all rules")
	fs.BoolVar(&o.version, "version", false, "print version")
	fs.BoolVar(&o.staged, "staged-only", false, "with --changed: lint the staged (index) version of each file")
	fs.BoolVar(&o.fix, "fix", false, "apply safe fixes: remove unused resources, repair duplicate ext ids")
	fs.BoolVar(&o.dryRun, "dry-run", false, "with --fix: only list what would change")
	fs.Var(&o.changed, "changed", "lint only files changed vs REF (default HEAD), incl. staged and untracked; use --changed=REF")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: tscnlint [flags] [paths...]\n       tscnlint hooks install [--force]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(reorder(args)); err != nil {
		if err == flag.ErrHelp {
			return ExitOK, nil
		}
		return 0, usageError{"invalid flags"}
	}
	o.paths = fs.Args()
	if o.version {
		fmt.Fprintln(stdout, "tscnlint", Version)
		return ExitOK, nil
	}
	if o.listRules {
		for _, d := range rules.All() {
			fmt.Fprintln(stdout, rules.Describe(d))
		}
		return ExitOK, nil
	}
	if o.fix && o.staged {
		return 0, usageError{"--fix cannot be combined with --staged-only (it edits working tree files)"}
	}
	if o.dryRun && !o.fix {
		return 0, usageError{"--dry-run requires --fix"}
	}
	if o.staged && !o.changed.set {
		return 0, usageError{"--staged-only requires --changed"}
	}
	format := o.format
	if format == "" {
		format = "text"
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			format = "github"
		}
	}
	if !report.ValidFormat(format) {
		return 0, usageError{fmt.Sprintf("unknown --format %q", format)}
	}

	start := time.Now()
	cwd, err := os.Getwd()
	if err != nil {
		return 0, err
	}
	root := o.root
	if root == "" {
		root, err = project.FindRoot(cwd)
		if err != nil {
			return 0, usageError{err.Error()}
		}
	} else {
		if root, err = filepath.Abs(root); err != nil {
			return 0, err
		}
		if _, err := os.Stat(filepath.Join(root, "project.godot")); err != nil {
			return 0, usageError{"no project.godot in " + root}
		}
	}

	cfgPath, required := filepath.Join(root, config.FileName), false
	if o.configPath != "" {
		cfgPath, required = o.configPath, true
	}
	cfg, err := config.Load(cfgPath, required)
	if err != nil {
		return 0, usageError{err.Error()}
	}
	set := rules.NewSettings()
	if err := cfg.Apply(set); err != nil {
		return 0, usageError{err.Error()}
	}
	for _, kv := range []struct {
		list string
		dst  map[string]bool
	}{{o.enable, set.Enabled}, {o.disable, set.Off}} {
		ids, err := config.ResolveRules(kv.list)
		if err != nil {
			return 0, usageError{err.Error()}
		}
		for _, id := range ids {
			kv.dst[id] = true
		}
	}
	for id := range set.Enabled {
		delete(set.Off, id) // --enable wins over a config "off"
	}
	for _, id := range mustIDs(o.disable) {
		delete(set.Enabled, id)
	}
	strict := o.strict || cfg.Strict

	ix, err := project.Build(root)
	if err != nil {
		return 0, err
	}
	targets, err := targets(root, cwd, &o, cfg.Exclude)
	if err != nil {
		return 0, err
	}
	files, err := load(root, targets, o.staged)
	if err != nil {
		return 0, err
	}
	if o.fix {
		if err := applyFixes(root, files, o.dryRun, stderr); err != nil {
			return 0, err
		}
	}
	for _, f := range files {
		ix.Add(f)
	}
	ctx := &rules.Context{Proj: ix, WholeProject: len(o.paths) == 0 && !o.changed.set, DuplicateUIDs: ix.DuplicateUIDs()}
	findings := rules.Run(ctx, files, set)
	sum := report.Summarize(findings, len(files), time.Since(start))
	ro := report.Options{Color: useColor(stdout), Verbose: o.verbose, Version: Version}
	if err := report.Write(stdout, format, findings, sum, ro); err != nil {
		return 0, err
	}
	if sum.Errors > 0 || strict && sum.Warnings > 0 {
		return ExitFindings, nil
	}
	return ExitOK, nil
}

func mustIDs(list string) []string {
	ids, _ := config.ResolveRules(list)
	return ids
}

// targets decides which project-relative files to lint.
func targets(root, cwd string, o *options, excludes []string) ([]string, error) {
	var rels []string
	switch {
	case o.changed.set:
		var names []string
		var err error
		if o.staged {
			names, err = gitfiles.Staged(root)
		} else {
			names, err = gitfiles.Changed(root, o.changed.ref)
		}
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if project.IsLintable(n) {
				rels = append(rels, n)
			}
		}
		if len(o.paths) > 0 { // narrow to the given paths
			want, err := collect(root, cwd, o.paths)
			if err != nil {
				return nil, err
			}
			keep := map[string]bool{}
			for _, w := range want {
				keep[w] = true
			}
			var f []string
			for _, r := range rels {
				if keep[r] {
					f = append(f, r)
				}
			}
			rels = f
		}
	default:
		var err error
		if rels, err = collect(root, cwd, o.paths); err != nil {
			return nil, err
		}
	}
	var out []string
	for _, r := range rels {
		if project.Excluded(r, excludes) || strings.HasPrefix(r, ".godot/") {
			continue
		}
		if !o.staged {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(r))); err != nil {
				continue // deleted or vanished
			}
		}
		out = append(out, r)
	}
	sort.Strings(out)
	return out, nil
}

// reorder lets flags follow positional arguments.
func reorder(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func useColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// collect expands paths to project-relative lintable files.
func collect(root, cwd string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return project.Walk(root, root, nil, project.IsLintable)
	}
	var out []string
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		st, err := os.Stat(p)
		if err != nil {
			return nil, usageError{err.Error()}
		}
		if st.IsDir() {
			fs, err := project.Walk(root, p, nil, project.IsLintable)
			if err != nil {
				return nil, err
			}
			out = append(out, fs...)
			continue
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil, usageError{p + " is outside the project root"}
		}
		if project.IsLintable(rel) {
			out = append(out, filepath.ToSlash(rel))
		}
	}
	return out, nil
}

// load reads and parses files with a worker pool, preserving order.
func load(root string, rels []string, staged bool) ([]*model.File, error) {
	files := make([]*model.File, len(rels))
	errs := make([]error, len(rels))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				abs := filepath.Join(root, filepath.FromSlash(rels[i]))
				var src []byte
				var err error
				if staged {
					src, err = gitfiles.StagedContent(root, rels[i])
				} else {
					src, err = os.ReadFile(abs)
				}
				if err != nil {
					errs[i] = err
					continue
				}
				files[i] = model.Parse(rels[i], src)
				files[i].AbsPath = abs
			}
		}()
	}
	for i := range rels {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return nil, e
		}
	}
	return files, nil
}

// Lint parses the project-relative files and runs the rules without a project index.
func Lint(root string, rels []string, set *rules.Settings) ([]rules.Finding, []*model.File, error) {
	files, err := load(root, rels, false)
	if err != nil {
		return nil, nil, err
	}
	ix, err := project.Build(root)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files {
		ix.Add(f)
	}
	return rules.Run(&rules.Context{Proj: ix, WholeProject: true, DuplicateUIDs: ix.DuplicateUIDs()}, files, set), files, nil
}

// LintDir lints every scene and resource below root.
func LintDir(root string, set *rules.Settings) ([]rules.Finding, []*model.File, error) {
	rels, err := project.Walk(root, root, nil, project.IsLintable)
	if err != nil {
		return nil, nil, err
	}
	return Lint(root, rels, set)
}

// applyFixes runs the safe fixers over files, writes changed files (unless
// dryRun) and replaces their parsed form in files so the lint run that
// follows reports what is left.
func applyFixes(root string, files []*model.File, dryRun bool, log io.Writer) error {
	for i, f := range files {
		abs := filepath.Join(root, filepath.FromSlash(f.Path))
		src, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		res := fix.Apply(f.Path, src)
		for _, n := range res.Skipped {
			fmt.Fprintf(log, "%s: not fixed: %s\n", f.Path, n)
		}
		if !res.Changed {
			continue
		}
		for _, a := range res.Applied {
			if dryRun {
				fmt.Fprintf(log, "%s: would fix: %s\n", f.Path, a)
			} else {
				fmt.Fprintf(log, "%s: fixed: %s\n", f.Path, a)
			}
		}
		if dryRun {
			continue
		}
		if err := writeAtomic(abs, res.Src); err != nil {
			return err
		}
		nf := model.Parse(f.Path, res.Src)
		nf.AbsPath = abs
		files[i] = nf
	}
	return nil
}

func writeAtomic(path string, data []byte) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tscnlint-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), st.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
