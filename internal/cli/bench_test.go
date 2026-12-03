package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

// genProject writes a project with n scenes of realistic shape: 6 ext
// resources, 3 sub resources, 25 nodes, 5 connections, one instanced scene.
func genProject(tb testing.TB, n int) string {
	dir := tb.TempDir()
	os.WriteFile(filepath.Join(dir, "project.godot"), []byte("config_version=5\n"), 0o644)
	for i := 0; i < 6; i++ {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("tex%d.png", i)), nil, 0o644)
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("tex%d.png.import", i)), []byte(fmt.Sprintf("[remap]\nuid=\"uid://tex%d\"\n", i)), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "child.tscn"), []byte("[gd_scene format=3 uid=\"uid://child\"]\n\n[node name=\"Child\" type=\"Node2D\"]\n\n[node name=\"Part\" type=\"Node2D\" parent=\".\"]\n"), 0o644)
	for i := 0; i < n; i++ {
		var s []byte
		app := func(f string, a ...any) { s = append(s, fmt.Sprintf(f, a...)...) }
		app("[gd_scene format=3 uid=\"uid://scene%d\"]\n\n", i)
		for j := 0; j < 6; j++ {
			app("[ext_resource type=\"Texture2D\" uid=\"uid://tex%d\" path=\"res://tex%d.png\" id=\"%d_t\"]\n", j, j, j)
		}
		app("[ext_resource type=\"PackedScene\" uid=\"uid://child\" path=\"res://child.tscn\" id=\"9_c\"]\n\n")
		for j := 0; j < 3; j++ {
			app("[sub_resource type=\"RectangleShape2D\" id=\"S%d\"]\nsize = Vector2(%d, 10)\n\n", j, j)
		}
		app("[node name=\"Root\" type=\"Node2D\"]\n\n")
		for j := 0; j < 24; j++ {
			app("[node name=\"N%d\" type=\"Sprite2D\" parent=\".\"]\ntexture = ExtResource(\"%d_t\")\nposition = Vector2(%d, %d)\nshape = SubResource(\"S%d\")\n\n", j, j%6, j, j*2, j%3)
		}
		app("[node name=\"Inst\" parent=\".\" instance=ExtResource(\"9_c\")]\n\n[node name=\"X\" type=\"Node2D\" parent=\"Inst/Part\"]\n\n")
		for j := 0; j < 5; j++ {
			app("[connection signal=\"ready\" from=\"N%d\" to=\".\" method=\"_h%d\"]\n", j, j)
		}
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("scene%04d.tscn", i)), s, 0o644)
	}
	return dir
}

func BenchmarkLintProject(b *testing.B) {
	dir := genProject(b, 1000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fs, files, err := LintDir(dir, rules.NewSettings())
		if err != nil || len(files) != 1001 {
			b.Fatal(err, len(files))
		}
		for _, f := range fs {
			if f.Severity == rules.Error {
				b.Fatalf("generated project must be clean: %+v", f)
			}
		}
	}
}

// TestLintProjectBudget is the CI gate: 1,000 scenes must lint in under 1 s.
func TestLintProjectBudget(t *testing.T) {
	if testing.Short() || raceEnabled { // the race detector slows everything ~10x
		t.Skip("slow")
	}
	dir := genProject(t, 1000)
	start := time.Now()
	if _, _, err := LintDir(dir, rules.NewSettings()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("linting 1,000 scenes took %v, budget is 1s", d)
	} else {
		t.Logf("1,000 scenes in %v", d)
	}
}
