package rules

import (
	"strings"
	"testing"

	"github.com/mobiuscode-com/tscnlint/internal/model"
)

const anchorSrc = "; a comment\n[gd_scene format=3]\n\n" +
	"[ext_resource type=\"Script\" path=\"res://menu.gd\" id=\"2_b\"]\n\n" +
	"[node name=\"R\" type=\"Node2D\"]\nnode_paths = PackedStringArray(\"../Gone\")\n"

func TestAnchorAt(t *testing.T) {
	f := model.Parse("s.tscn", []byte(anchorSrc))
	if got, want := anchorAt(f, 4), `tag:ext_resource type=string(Script) path=string(res://menu.gd) id=string(2_b)`; got != want {
		t.Errorf("tag anchor:\n got %q\nwant %q", got, want)
	}
	// a finding on a property line is anchored by tag plus that property
	if got, want := anchorAt(f, 7), `tag:node name=string(R) type=string(Node2D) prop:node_paths=call(PackedStringArray,string(../Gone))`; got != want {
		t.Errorf("property anchor:\n got %q\nwant %q", got, want)
	}
	// a line above the first tag belongs to no source construct
	if got := anchorAt(f, 1); got != "" {
		t.Errorf("anchor outside any tag = %q, want empty", got)
	}
}

// TestAnchorIgnoresLoadSteps guards the findings that report on the header line
// (TL003, TL201, TL121): load_steps only counts the resources of the file, and
// Godot rewrites it on every save that adds or removes one, so it must not take
// part in the anchor. The attributes that carry meaning still must.
func TestAnchorIgnoresLoadSteps(t *testing.T) {
	header := func(attrs string) *model.File {
		return model.Parse("s.tscn", []byte("[gd_scene "+attrs+"]\n\n[node name=\"R\" type=\"Node2D\"]\n"))
	}
	plain := header(`format=3 uid="uid://sc1"`)
	steps := header(`load_steps=2 format=3 uid="uid://sc1"`)
	if got, want := anchorAt(steps, 1), anchorAt(plain, 1); got != want {
		t.Errorf("load_steps changed the header anchor:\n got %q\nwant %q", got, want)
	}
	if got, want := anchorAt(steps, 1), `tag:gd_scene format=number(3) uid=string(uid://sc1)`; got != want {
		t.Errorf("header anchor:\n got %q\nwant %q", got, want)
	}
	renamed := header(`load_steps=3 format=3 uid="uid://other"`)
	if anchorAt(renamed, 1) == anchorAt(steps, 1) {
		t.Error("another uid produced the same anchor, so two findings would collide")
	}
}

// TestAnchorIgnoresLineNumbers covers what the gitlab reporter fingerprints:
// the same source content anchors the same finding, no matter how many lines
// were inserted above it.
func TestAnchorIgnoresLineNumbers(t *testing.T) {
	f := model.Parse("s.tscn", []byte(anchorSrc))
	before := anchorAt(f, 7)
	shifted := model.Parse("s.tscn", []byte(strings.Repeat("; inserted\n", 3)+anchorSrc))
	if got := anchorAt(shifted, 10); got != before {
		t.Errorf("anchor changed when lines were inserted:\n got %q\nwant %q", got, before)
	}
	// Run attaches the anchor to every finding of a file it parsed
	found := false
	for _, fd := range Run(&Context{}, []*model.File{shifted}, nil) {
		if fd.RuleID != "TL103" {
			continue
		}
		found = true
		if want := anchorAt(f, 4); fd.Anchor != want {
			t.Errorf("TL103 on line %d anchored %q, want %q", fd.Line, fd.Anchor, want)
		}
	}
	if !found {
		t.Fatal("fixture no longer reports TL103")
	}
}

// TestAnchorMultiLineValue documents why the gitlab reporter needs a counter at
// all: a reference inside a value that spans several lines starts no property,
// so all of them share the anchor of the enclosing tag and only the counter of
// the reporter tells the findings apart.
func TestAnchorMultiLineValue(t *testing.T) {
	src := "[gd_scene format=3]\n\n[node name=\"R\" type=\"Node2D\"]\nmetadata = {\n" +
		"\"a\": ExtResource(\"gone_a\"),\n\"b\": ExtResource(\"gone_b\")\n}\n"
	f := model.Parse("m.tscn", []byte(src))
	if a, b := anchorAt(f, 5), anchorAt(f, 6); a == "" || a != b {
		t.Errorf("refs inside one value must share the tag anchor, got %q and %q", a, b)
	}
	anchors := map[string]int{}
	for _, fd := range Run(&Context{}, []*model.File{f}, nil) {
		if fd.RuleID == "TL102" {
			anchors[fd.Anchor]++
		}
	}
	if len(anchors) != 1 || anchors[anchorAt(f, 5)] != 2 {
		t.Errorf("the two undefined refs did not share one anchor: %v", anchors)
	}
}
