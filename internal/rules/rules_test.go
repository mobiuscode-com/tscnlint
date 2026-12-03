package rules

import (
	"testing"

	"github.com/mobiuscode-com/tscnlint/internal/model"
)

func TestSuppressionComment(t *testing.T) {
	src := "[gd_scene format=3]\n\n; tscnlint:disable TL103\n[ext_resource type=\"Texture2D\" path=\"res://a.png\" id=\"1_a\"]\n[ext_resource type=\"Texture2D\" path=\"res://b.png\" id=\"2_b\"]\n\n[node name=\"R\" type=\"Node\"]\n"
	f := model.Parse("s.tscn", []byte(src))
	got := Run(&Context{}, []*model.File{f}, nil)
	var lines []int
	for _, fd := range got {
		if fd.RuleID == "TL103" {
			lines = append(lines, fd.Line)
		}
	}
	if len(lines) != 1 || lines[0] != 5 {
		t.Fatalf("TL103 lines %v, want only line 5", lines)
	}
}

func TestFormat2Skipped(t *testing.T) {
	f := model.Parse("old.tscn", []byte("[gd_scene load_steps=2 format=2]\n\n[node name=\"R\" type=\"Node\"]\nx = ExtResource( 1 )\n"))
	got := Run(&Context{}, []*model.File{f}, nil)
	if len(got) != 1 || got[0].Severity != Info {
		t.Fatalf("%+v", got)
	}
}

func TestClosestPath(t *testing.T) {
	if got := closestPath("Props/Shelf", []string{".", "Props", "Props/Shelves", "Other/Zzzzzzz"}); got != "Props/Shelves" {
		t.Errorf("got %q", got)
	}
	if got := closestPath("A/Quuxxx", []string{"A/Bar"}); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestRegistryComplete(t *testing.T) {
	if n := len(All()); n != 26 {
		t.Errorf("%d rules registered, design lists 26", n)
	}
}
