package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
}

func edit(t *testing.T, path, old, new string) {
	t.Helper()
	raw, _ := os.ReadFile(path)
	crlf := strings.Contains(string(raw), "\r\n") // checkouts with autocrlf
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.Contains(text, old) {
		t.Fatalf("%q not in %s", old, path)
	}
	text = strings.Replace(text, old, new, 1)
	if crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	os.WriteFile(path, []byte(text), 0o644)
}

func lint(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	t.Setenv("GITHUB_ACTIONS", "") // CI sets it, which would switch the default format to github
	var out, errb bytes.Buffer
	code := Main(append([]string{"--root", dir}, args...), &out, &errb)
	return code, out.String() + errb.String()
}

func gitRepo(t *testing.T) string {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	copyDir(t, "../../testdata/clean", dir)
	sh(t, dir, "init", "-q", "-b", "main")
	sh(t, dir, "add", "-A")
	sh(t, dir, "commit", "-qm", "base")
	return dir
}

// Two branches each add an ext_resource id and a node to the same scene at
// different places; git rebases them without conflict, yet the result has a
// duplicate id and a duplicate node.
func TestRebaseSimulation(t *testing.T) {
	dir := gitRepo(t)
	scene := filepath.Join(dir, "scenes/main.tscn")
	sh(t, dir, "checkout", "-q", "-b", "feature")
	edit(t, scene, `id="1_scr"]`+"\n", `id="1_scr"]`+"\n"+`[ext_resource type="Texture2D" path="res://art/icon.png" id="9_new"]`+"\n")
	edit(t, scene, `[node name="Inst"`, `[node name="Extra" type="Node2D" parent="." unique_id=3001]`+"\n\n"+`[node name="Inst"`)
	sh(t, dir, "commit", "-qam", "feature")
	sh(t, dir, "checkout", "-q", "main")
	edit(t, scene, `id="4_shp"]`+"\n", `id="4_shp"]`+"\n"+`[ext_resource type="Texture2D" path="res://art/icon.png" id="9_new"]`+"\n")
	edit(t, scene, `[connection`, `[node name="Extra" type="Node2D" parent="." unique_id=3002]`+"\n\n"+`[connection`)
	sh(t, dir, "commit", "-qam", "main change")
	sh(t, dir, "checkout", "-q", "feature")
	sh(t, dir, "rebase", "main") // must succeed without conflicts

	code, out := lint(t, dir)
	if code != ExitFindings {
		t.Fatalf("exit %d, want 1\n%s", code, out)
	}
	for _, id := range []string{"TL101", "TL203"} {
		if !strings.Contains(out, id) {
			t.Errorf("missing %s in\n%s", id, out)
		}
	}
	// --changed relative to the commit before the rebased one sees the scene
	if code, out := lint(t, dir, "--changed=HEAD~1"); code != ExitFindings || !strings.Contains(out, "scenes/main.tscn") {
		t.Errorf("--changed: exit %d\n%s", code, out)
	}
}

func TestChangedAndStaged(t *testing.T) {
	dir := gitRepo(t)
	if code, out := lint(t, dir, "--changed"); code != 0 || !strings.Contains(out, "0 of 0 files") {
		t.Fatalf("clean tree: %d\n%s", code, out)
	}
	scene := filepath.Join(dir, "scenes/main.tscn")
	edit(t, scene, `texture = ExtResource("2_ico")`, `texture = ExtResource("nope")`)
	sh(t, dir, "add", "scenes/main.tscn")
	// make the working tree clean again; the staged version is still broken
	edit(t, scene, `ExtResource("nope")`, `ExtResource("2_ico")`)
	if code, out := lint(t, dir, "--changed", "--staged-only"); code != ExitFindings || !strings.Contains(out, "TL102") {
		t.Fatalf("staged: %d\n%s", code, out)
	}
	if code, out := lint(t, dir, "--changed"); code != 0 { // worktree equals HEAD again
		t.Fatalf("worktree vs HEAD: %d\n%s", code, out)
	}
	// untracked files are linted by --changed
	os.WriteFile(filepath.Join(dir, "scenes/new.tscn"), []byte("[gd_scene format=3]\n\n[node name=\"N\" type=\"Node\"]\nx = ExtResource(\"q\")\n"), 0o644)
	if _, out := lint(t, dir, "--changed"); !strings.Contains(out, "scenes/new.tscn") {
		t.Errorf("untracked file missing:\n%s", out)
	}
}

func TestHooksInstall(t *testing.T) {
	dir := gitRepo(t)
	var out, errb bytes.Buffer
	if code := Main([]string{"hooks", "install", "--root", dir}, &out, &errb); code != 0 {
		t.Fatalf("%d %s%s", code, out.String(), errb.String())
	}
	for _, h := range []string{"pre-commit", "post-rewrite", "post-merge"} {
		st, err := os.Stat(filepath.Join(dir, ".git/hooks", h))
		// Windows has no exec bit; git for Windows runs hooks via sh regardless
		if err != nil || runtime.GOOS != "windows" && st.Mode()&0o100 == 0 {
			t.Errorf("hook %s: %v", h, err)
		}
	}
	// an existing foreign hook is kept without --force
	p := filepath.Join(dir, ".git/hooks/pre-commit")
	os.WriteFile(p, []byte("#!/bin/sh\necho mine\n"), 0o755)
	out.Reset()
	Main([]string{"hooks", "install", "--root", dir}, &out, &errb)
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "mine") || !strings.Contains(out.String(), "skipped") {
		t.Errorf("foreign hook overwritten: %s", out.String())
	}
	Main([]string{"hooks", "install", "--force", "--root", dir}, &out, &errb)
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "mine") {
		t.Error("--force did not overwrite")
	}
}

func TestConfigAndFlags(t *testing.T) {
	dir := t.TempDir()
	copyDir(t, "../../testdata/rules/TL103_ext_unused", dir)
	// TL103 is a warning: passes normally, fails with --strict
	if code, _ := lint(t, dir); code != 0 {
		t.Errorf("warning should not fail: %d", code)
	}
	if code, _ := lint(t, dir, "--strict"); code != ExitFindings {
		t.Errorf("--strict should fail: %d", code)
	}
	if code, _ := lint(t, dir, "--strict", "--disable", "ext-unused"); code != 0 {
		t.Errorf("--disable by name: %d", code)
	}
	os.WriteFile(filepath.Join(dir, ".tscnlint.yaml"), []byte("rules:\n  TL103: error\n"), 0o644)
	if code, out := lint(t, dir); code != ExitFindings || !strings.Contains(out, "error") {
		t.Errorf("severity override: %d\n%s", code, out)
	}
	os.WriteFile(filepath.Join(dir, ".tscnlint.yaml"), []byte("exclude:\n  - \"*.tscn\"\n"), 0o644)
	if _, out := lint(t, dir); !strings.Contains(out, "0 of 0 files") {
		t.Errorf("exclude:\n%s", out)
	}
	os.WriteFile(filepath.Join(dir, ".tscnlint.yaml"), []byte("rules:\n  TL999: off\n"), 0o644)
	if code, _ := lint(t, dir); code != ExitUsage {
		t.Errorf("unknown rule in config should be a usage error: %d", code)
	}
	if code, _ := lint(t, t.TempDir()); code != ExitUsage {
		t.Errorf("missing project root should be a usage error: %d", code)
	}
}

func TestOptInRule(t *testing.T) {
	dir := t.TempDir()
	copyDir(t, "../../testdata/rules/TL303_connection_method_missing", dir)
	if _, out := lint(t, dir); strings.Contains(out, "TL303") {
		t.Errorf("TL303 must be opt-in:\n%s", out)
	}
	if _, out := lint(t, dir, "--enable", "TL303"); !strings.Contains(out, "TL303") {
		t.Errorf("--enable TL303 had no effect:\n%s", out)
	}
}

func TestFixFlag(t *testing.T) {
	dir := t.TempDir()
	copyDir(t, "../../testdata/clean", dir)
	scene := filepath.Join(dir, "scenes/main.tscn")
	edit(t, scene, `[sub_resource type="RectangleShape2D" id="RectangleShape2D_x1"]`, `[sub_resource type="Resource" id="Dead"]`+"\n\n"+`[sub_resource type="RectangleShape2D" id="RectangleShape2D_x1"]`)
	edit(t, scene, `[node name="Inst"`, `[node name="Gone" type="Node2D" parent="Missing"]`+"\n\n"+`[node name="Inst"`)
	before, _ := os.ReadFile(scene)
	if code, out := lint(t, dir, "--fix", "--dry-run", "--strict"); code != ExitFindings || !strings.Contains(out, "TL114") {
		t.Fatalf("dry run: %d\n%s", code, out)
	}
	if after, _ := os.ReadFile(scene); string(after) != string(before) {
		t.Fatal("--dry-run modified the file")
	}
	code, out := lint(t, dir, "--fix", "--strict")
	after, _ := os.ReadFile(scene)
	if strings.Contains(string(after), `"Dead"`) {
		t.Errorf("unused sub_resource not removed:\n%s", after)
	}
	if !strings.Contains(out, "fixed: removed unused [sub_resource]") || !strings.Contains(out, "TL202") || code != ExitFindings {
		t.Errorf("fix log / remaining findings (TL202 is report-only): %d\n%s", code, out)
	}
	if code, _ := lint(t, dir, "--fix", "--staged-only", "--changed"); code != ExitUsage {
		t.Errorf("--fix with --staged-only: %d", code)
	}
}
