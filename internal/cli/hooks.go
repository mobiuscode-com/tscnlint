package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/gitfiles"
	"github.com/mobiuscode-com/tscnlint/internal/project"
)

const hookMarker = "# installed by tscnlint"

var hooks = []struct{ name, body string }{
	{"pre-commit", `exec tscnlint --changed --staged-only
`},
	{"post-rewrite", `# $1 is "rebase" or "amend"; this hook cannot block the rebase
[ "$1" = rebase ] || exit 0
tscnlint --changed=ORIG_HEAD || {
  echo "################################################################"
  echo "# tscnlint: the rebase produced broken scenes, see above        #"
  echo "################################################################"
}
exit 0
`},
	{"post-merge", `tscnlint --changed=ORIG_HEAD || {
  echo "################################################################"
  echo "# tscnlint: the merge produced broken scenes, see above         #"
  echo "################################################################"
}
exit 0
`},
}

func hookScript(body string) string {
	return "#!/bin/sh\n" + hookMarker + "\ncommand -v tscnlint >/dev/null 2>&1 || { echo 'tscnlint not found in PATH, skipping' >&2; exit 0; }\n" + body
}

func runHooks(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 || args[0] != "install" {
		return 0, usageError{"usage: tscnlint hooks install [--force]"}
	}
	fs := flag.NewFlagSet("hooks install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	force := fs.Bool("force", false, "overwrite existing hooks")
	root := fs.String("root", "", "project root")
	if err := fs.Parse(args[1:]); err != nil {
		return 0, usageError{"invalid flags"}
	}
	dir := *root
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return 0, err
		}
		if dir, err = project.FindRoot(cwd); err != nil {
			return 0, usageError{err.Error()}
		}
	}
	hdir, err := gitfiles.HooksDir(dir)
	if err != nil {
		return 0, usageError{err.Error()}
	}
	if err := os.MkdirAll(hdir, 0o755); err != nil {
		return 0, err
	}
	for _, h := range hooks {
		p := filepath.Join(hdir, h.name)
		if old, err := os.ReadFile(p); err == nil && !*force && !strings.Contains(string(old), hookMarker) {
			fmt.Fprintf(stdout, "skipped %s: a hook already exists (use --force to overwrite)\n", p)
			continue
		}
		if err := os.WriteFile(p, []byte(hookScript(h.body)), 0o755); err != nil {
			return 0, err
		}
		fmt.Fprintf(stdout, "installed %s\n", p)
	}
	return ExitOK, nil
}
