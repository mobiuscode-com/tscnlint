package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		pat, p string
		want   bool
	}{
		{"addons/**", "addons/x/y.tscn", true},
		{"addons/**", "addons", true},
		{"addons/**", "scenes/a.tscn", false},
		{"**/*.tres", "a/b/c.tres", true},
		{"**/*.tres", "c.tres", true},
		{"scenes/*.tscn", "scenes/a/b.tscn", false},
		{"scenes/?.tscn", "scenes/a.tscn", true},
	}
	for _, c := range cases {
		if got := GlobMatch(c.pat, c.p); got != c.want {
			t.Errorf("GlobMatch(%q,%q)=%v", c.pat, c.p, got)
		}
	}
}

func write(t *testing.T, root, rel, body string) {
	p := filepath.Join(root, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIndexAndWalk(t *testing.T) {
	root := t.TempDir()
	write(t, root, "project.godot", "")
	write(t, root, "a.tscn", "[gd_scene format=3 uid=\"uid://scene1\"]\n")
	write(t, root, "s.gd", "")
	write(t, root, "s.gd.uid", "uid://script1\n")
	write(t, root, "t.png", "")
	write(t, root, "t.png.import", "[remap]\n\nimporter=\"texture\"\nuid=\"uid://tex1\"\n\n[deps]\nsource_file=\"res://t.png\"\n")
	write(t, root, "ignored/.gdignore", "")
	write(t, root, "ignored/b.tscn", "[gd_scene format=3 uid=\"uid://scene1\"]\n")
	write(t, root, ".godot/c.tscn", "")
	ix, err := Build(root)
	if err != nil {
		t.Fatal(err)
	}
	for file, uid := range map[string]string{"a.tscn": "uid://scene1", "s.gd": "uid://script1", "t.png": "uid://tex1"} {
		if got := ix.UIDOfFile(file); got != uid {
			t.Errorf("%s: uid %q want %q", file, got, uid)
		}
	}
	if len(ix.DuplicateUIDs()) != 0 {
		t.Errorf("a .gdignore'd directory must not take part: %v", ix.DuplicateUIDs())
	}
	if ix.Exists("ignored/b.tscn") || ix.Exists(".godot/c.tscn") || !ix.Exists("s.gd") {
		t.Error("Exists mismatch")
	}
	if got, _ := Walk(root, root, nil, IsLintable); len(got) != 1 || got[0] != "a.tscn" {
		t.Errorf("walk: %v", got)
	}
}

func TestFindRoot(t *testing.T) {
	root := t.TempDir()
	write(t, root, "project.godot", "")
	write(t, root, "a/b/c.txt", "")
	got, err := FindRoot(filepath.Join(root, "a/b"))
	if err != nil || got != root {
		t.Fatalf("%q %v", got, err)
	}
}
