package cli

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// glFinding is one entry of a GitLab Code Quality report.
type glFinding struct {
	Description string `json:"description"`
	CheckName   string `json:"check_name"`
	Severity    string `json:"severity"`
	Fingerprint string `json:"fingerprint"`
	Location    struct {
		Path  string              `json:"path"`
		Lines struct{ Begin int } `json:"lines"`
	} `json:"location"`
}

// gitlabReport runs `tscnlint --format gitlab -v` on dir and decodes the report.
func gitlabReport(t *testing.T, dir string, args ...string) []glFinding {
	t.Helper()
	code, out := lint(t, dir, append([]string{"--format", "gitlab", "-v"}, args...)...)
	var fs []glFinding
	if err := json.Unmarshal([]byte(out), &fs); err != nil {
		t.Fatalf("exit %d: output is not a Code Quality array: %v\n%s", code, err, out)
	}
	return fs
}

// TestGitLabMatchesJSON guards the consistency requirement: gitlab and json
// report exactly the same findings for the same input and flags, because both
// render one rules.Run result rather than running their own pipeline.
func TestGitLabMatchesJSON(t *testing.T) {
	const dir = "../../testdata/rules/TL202_cross_scene"
	for _, flags := range [][]string{
		{"-v"},
		{"-v", "--enable", "TL303"},
		{"-v", "--disable", "TL207,TL208"},
		{"-v", "--strict"},
	} {
		compareReports(t, dir, flags)
	}
}

// TestGitLabMatchesJSONWhenChanged checks the same for the narrowed run git
// users make in CI, where --changed lints only the diff.
func TestGitLabMatchesJSONWhenChanged(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	copyDir(t, "../../testdata/rules/TL202_cross_scene", dir)
	sh(t, dir, "init", "-q", "-b", "main")
	sh(t, dir, "add", "-A")
	sh(t, dir, "commit", "-qm", "base")
	edit(t, filepath.Join(dir, "outer.tscn"),
		`[node name="Outer" type="Node2D" node_paths=PackedStringArray("pal")]`,
		"; touched\n"+`[node name="Outer" type="Node2D" node_paths=PackedStringArray("pal")]`)
	compareReports(t, dir, []string{"-v", "--changed"})
}

// compareReports runs both machine formats over dir with flags and asserts they
// list the same findings in the same order.
func compareReports(t *testing.T, dir string, flags []string) {
	t.Helper()
	codeJSON, outJSON := lint(t, dir, append([]string{"--format", "json"}, flags...)...)
	codeGL, outGL := lint(t, dir, append([]string{"--format", "gitlab"}, flags...)...)
	if codeJSON != codeGL {
		t.Errorf("%v: exit code %d with gitlab, %d with json", flags, codeGL, codeJSON)
	}
	var doc struct {
		Findings []struct {
			RuleID  string `json:"rule_id"`
			File    string `json:"file"`
			Line    int    `json:"line"`
			Message string `json:"message"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(outJSON), &doc); err != nil {
		t.Fatalf("%v: json output: %v\n%s", flags, err, outJSON)
	}
	var gl []glFinding
	if err := json.Unmarshal([]byte(outGL), &gl); err != nil {
		t.Fatalf("%v: gitlab output: %v\n%s", flags, err, outGL)
	}
	if len(gl) == 0 || len(gl) != len(doc.Findings) {
		t.Fatalf("%v: %d gitlab findings, %d json findings", flags, len(gl), len(doc.Findings))
	}
	for i := range gl {
		g, j := gl[i], doc.Findings[i]
		if g.CheckName != j.RuleID || g.Location.Path != j.File ||
			g.Location.Lines.Begin != j.Line || g.Description != j.Message {
			t.Errorf("%v: finding %d differs:\n gitlab %+v\n json    %+v", flags, i, g, j)
		}
	}
}

func TestGitLabCleanProject(t *testing.T) {
	code, out := lint(t, "../../testdata/clean", "--format", "gitlab")
	if code != ExitOK {
		t.Fatalf("exit code %d, want %d: %s", code, ExitOK, out)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("clean run printed %q, want []", out)
	}
}

func TestGitLabReportsErrors(t *testing.T) {
	const dir = "../../testdata/rules/TL202_cross_scene"
	code, _ := lint(t, dir, "--format", "gitlab")
	if code != ExitFindings {
		t.Fatalf("exit code %d, want %d", code, ExitFindings)
	}
	fs := gitlabReport(t, dir)
	majors := 0
	for _, f := range fs {
		if f.Severity == "major" {
			majors++
		}
		if p := f.Location.Path; strings.HasPrefix(p, "/") || strings.HasPrefix(p, "../") || strings.Contains(p, "\\") {
			t.Errorf("path %q is not project-relative", p)
		}
	}
	if majors != 4 {
		t.Errorf("%d major findings, want 4 (the four errors of the fixture)", majors)
	}
}

// TestGitLabFingerprintSurvivesEdits checks the property GitLab needs to keep a
// discussion attached to a finding: inserting lines above it moves the report
// entry but keeps its fingerprint.
func TestGitLabFingerprintSurvivesEdits(t *testing.T) {
	dir := t.TempDir()
	copyDir(t, "../../testdata/rules/TL202_cross_scene", dir)
	key := func(f glFinding) string { return f.CheckName + " " + f.Location.Path }
	before := map[string]string{}
	moved := map[string]int{}
	for _, f := range gitlabReport(t, dir) {
		before[key(f)] = f.Fingerprint
		moved[key(f)] = f.Location.Lines.Begin
	}
	if len(before) != 6 {
		t.Fatalf("fixture must report one finding per check_name and file, got %d", len(before))
	}
	edit(t, filepath.Join(dir, "cycle_a.tscn"), "[gd_scene format=3]", "; inserted\n; inserted\n[gd_scene format=3]")
	after := gitlabReport(t, dir)
	if len(after) != len(before) {
		t.Fatalf("%d findings after the edit, want %d", len(after), len(before))
	}
	shifted := false
	for _, f := range after {
		k := key(f)
		if fp, ok := before[k]; !ok {
			t.Errorf("new finding after the edit: %s", k)
		} else if fp != f.Fingerprint {
			t.Errorf("fingerprint of %s changed: %s -> %s", k, fp, f.Fingerprint)
		}
		if f.Location.Lines.Begin != moved[k] {
			shifted = true
		}
	}
	if !shifted {
		t.Error("the edit moved no line number, so the test proves nothing")
	}
}
