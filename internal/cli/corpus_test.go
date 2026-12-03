package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

func TestCrossSceneHints(t *testing.T) {
	fs, _, err := LintDir("../../testdata/rules/TL202_cross_scene", allRules())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range fs {
		if f.File == "outer.tscn" && f.RuleID == "TL202" {
			found = true
			if !strings.Contains(f.Hint, `"Arm/Body/Hand"`) {
				t.Errorf("hint %q does not name the closest path inside the instanced scene", f.Hint)
			}
		}
	}
	if !found {
		t.Fatal("no TL202 finding")
	}
}

// TestDemoProjectsCorpus lints every project of godotengine/godot-demo-projects
// (see `make corpus`) and expects no errors: any finding is a false positive
// or a real bug in the demos worth looking at.
func TestDemoProjectsCorpus(t *testing.T) {
	dir := os.Getenv("TSCNLINT_CORPUS")
	if dir == "" {
		t.Skip("set TSCNLINT_CORPUS to a godot-demo-projects checkout (make corpus)")
	}
	var roots []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "project.godot" {
			roots = append(roots, filepath.Dir(p))
		}
		return nil
	})
	if len(roots) == 0 {
		t.Fatal("no projects found in " + dir)
	}
	files := 0
	for _, root := range roots {
		rel, _ := filepath.Rel(dir, root)
		fs, parsed, err := LintDir(root, rules.NewSettings())
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		files += len(parsed)
		for _, f := range fs {
			if f.Severity == rules.Error {
				t.Errorf("%s: %s:%d:%d %s %s", rel, f.File, f.Line, f.Col, f.RuleID, f.Message)
			}
		}
	}
	t.Logf("%d projects, %d files", len(roots), files)
}
