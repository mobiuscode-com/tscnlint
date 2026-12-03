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
	"strings"
	"sync"
	"time"

	"github.com/mobiuscode/tscnlint/internal/model"
	"github.com/mobiuscode/tscnlint/internal/project"
	"github.com/mobiuscode/tscnlint/internal/report"
	"github.com/mobiuscode/tscnlint/internal/rules"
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
	root      string
	strict    bool
	verbose   bool
	listRules bool
	version   bool
	paths     []string
}

func run(args []string, stdout, stderr io.Writer) (int, error) {
	var o options
	fs := flag.NewFlagSet("tscnlint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.root, "root", "", "project root (default: nearest dir with project.godot)")
	fs.BoolVar(&o.strict, "strict", false, "warnings fail the run too")
	fs.BoolVar(&o.verbose, "v", false, "also print info findings and timing")
	fs.BoolVar(&o.verbose, "verbose", false, "also print info findings and timing")
	fs.BoolVar(&o.listRules, "list-rules", false, "print all rules")
	fs.BoolVar(&o.version, "version", false, "print version")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: tscnlint [flags] [paths...]")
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
	} else if root, err = filepath.Abs(root); err != nil {
		return 0, err
	}

	targets, err := collect(root, cwd, o.paths)
	if err != nil {
		return 0, err
	}
	files, err := load(root, targets)
	if err != nil {
		return 0, err
	}
	findings := rules.Run(&rules.Context{}, files, rules.NewSettings())
	sum := report.Summarize(findings, len(files), time.Since(start))
	report.Text(stdout, findings, sum, report.Options{Color: useColor(stdout), Verbose: o.verbose})
	if sum.Errors > 0 || o.strict && sum.Warnings > 0 {
		return ExitFindings, nil
	}
	return ExitOK, nil
}

// reorder lets flags follow positional arguments.
func reorder(args []string) []string {
	var flags, pos []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
		} else {
			pos = append(pos, a)
		}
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
func load(root string, rels []string) ([]*model.File, error) {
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
				src, err := os.ReadFile(abs)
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

// Lint parses the project-relative files and runs the rules.
func Lint(root string, rels []string, set *rules.Settings) ([]rules.Finding, []*model.File, error) {
	files, err := load(root, rels)
	if err != nil {
		return nil, nil, err
	}
	return rules.Run(&rules.Context{}, files, set), files, nil
}

// LintDir lints every scene and resource below root.
func LintDir(root string, set *rules.Settings) ([]rules.Finding, []*model.File, error) {
	rels, err := project.Walk(root, root, nil, project.IsLintable)
	if err != nil {
		return nil, nil, err
	}
	return Lint(root, rels, set)
}
