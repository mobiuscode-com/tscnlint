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
