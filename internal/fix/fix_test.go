package fix

import (
	"strings"
	"testing"

	"github.com/mobiuscode-com/tscnlint/internal/model"
	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

func apply(t *testing.T, src string) Result {
	t.Helper()
	r := Apply("s.tscn", []byte(src))
	// whatever was fixed must be stable
	if again := Apply("s.tscn", r.Src); again.Changed {
		t.Errorf("not idempotent:\n%s", again.Src)
	}
	return r
}

func findings(src []byte) map[string]int {
	f := model.Parse("s.tscn", src)
	out := map[string]int{}
	for _, fd := range rules.Run(&rules.Context{}, []*model.File{f}, nil) {
		out[fd.RuleID]++
	}
	return out
}

func TestRemoveUnused(t *testing.T) {
	in := `[gd_scene format=3]

[ext_resource type="Texture2D" path="res://a.png" id="1_a"]
[ext_resource type="Texture2D" path="res://b.png" id="2_b"]

[sub_resource type="Resource" id="A"]
inner = SubResource("B")

[sub_resource type="Resource" id="B"]

[sub_resource type="Resource" id="C"]

[node name="R" type="Node"]
t = ExtResource("2_b")
x = SubResource("C")
`
	want := `[gd_scene format=3]

[ext_resource type="Texture2D" path="res://b.png" id="2_b"]

[sub_resource type="Resource" id="C"]

[node name="R" type="Node"]
t = ExtResource("2_b")
x = SubResource("C")
`
	r := apply(t, in)
	if string(r.Src) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", r.Src, want)
	}
	if len(r.Applied) != 4 { // 1_a, A, then B (unused once A is gone)... plus pass bookkeeping
		t.Logf("applied: %v", r.Applied)
	}
	if got := findings(r.Src); got["TL103"]+got["TL114"] != 0 {
		t.Errorf("still unused: %v", got)
	}
}

func TestMergeIdenticalDuplicates(t *testing.T) {
	in := `[gd_scene format=3]

[ext_resource type="Texture2D" path="res://a.png" id="1_a"]
[ext_resource type="Texture2D" path="res://a.png" id="1_a"]

[node name="R" type="Node"]
t = ExtResource("1_a")
`
	r := apply(t, in)
	if strings.Count(string(r.Src), "[ext_resource") != 1 || !strings.Contains(string(r.Src), `ExtResource("1_a")`) {
		t.Fatalf("%s", r.Src)
	}
}

func TestRenumberAttributable(t *testing.T) {
	in := `[gd_scene format=3]

[ext_resource type="Script" path="res://a.gd" id="1_x"]
[ext_resource type="PackedScene" path="res://b.tscn" id="1_x"]

[node name="R" type="Node"]
script = ExtResource("1_x")

[node name="Inst" parent="." instance=ExtResource("1_x")]
`
	r := apply(t, in)
	if got := findings(r.Src); got["TL101"] != 0 || got["TL102"] != 0 || got["TL103"] != 0 {
		t.Fatalf("not clean: %v\n%s", got, r.Src)
	}
	if !strings.Contains(string(r.Src), `script = ExtResource("1_x")`) || strings.Contains(string(r.Src), `instance=ExtResource("1_x")`) {
		t.Fatalf("references misrouted:\n%s", r.Src)
	}
}

func TestAmbiguousLeftAlone(t *testing.T) {
	in := `[gd_scene format=3]

[ext_resource type="Texture2D" path="res://a.png" id="1_x"]
[ext_resource type="Texture2D" path="res://b.png" id="1_x"]

[node name="R" type="Node"]
t = ExtResource("1_x")
`
	r := apply(t, in)
	if r.Changed || len(r.Skipped) == 0 {
		t.Fatalf("ambiguous duplicate must not be touched: %+v", r)
	}
}

func TestNumericIDs(t *testing.T) {
	in := "[gd_scene format=3]\n\n[ext_resource type=\"Script\" path=\"res://a.gd\" id=1]\n[ext_resource type=\"PackedScene\" path=\"res://b.tscn\" id=1]\n\n[node name=\"R\" type=\"Node\"]\nscript = ExtResource(1)\n\n[node name=\"I\" parent=\".\" instance=ExtResource(1)]\n"
	r := apply(t, in)
	if got := findings(r.Src); got["TL101"] != 0 || got["TL102"] != 0 {
		t.Fatalf("%v\n%s", got, r.Src)
	}
}

func TestCRLFAndBOMPreserved(t *testing.T) {
	in := "\xEF\xBB\xBF[gd_scene format=3]\r\n\r\n[ext_resource type=\"Texture2D\" path=\"res://a.png\" id=\"1_a\"]\r\n\r\n[node name=\"R\" type=\"Node\"]\r\n"
	r := apply(t, in)
	want := "\xEF\xBB\xBF[gd_scene format=3]\r\n\r\n[node name=\"R\" type=\"Node\"]\r\n"
	if string(r.Src) != want {
		t.Fatalf("%q", r.Src)
	}
}

func TestBrokenFilesUntouched(t *testing.T) {
	for _, in := range []string{
		"[gd_scene format=3]\n\n[ext_resource type=\"Texture2D\" path=\"res://a.png\" id=\"1_a\"]\n<<<<<<< HEAD\n[node name=\"R\" type=\"Node\"]\n",
		"[gd_scene format=3]\n\n[ext_resource type=\"Texture2D\" path=\"res://a.png\" id=\"1_a\"]\n[node name=\"R\" type=\"Node\"\n",
		"[gd_scene format=2]\n\n[ext_resource path=\"res://a.png\" type=\"Texture\" id=1]\n",
	} {
		if r := Apply("s.tscn", []byte(in)); r.Changed {
			t.Errorf("changed:\n%s", r.Src)
		}
	}
}

func TestCleanFileUnchanged(t *testing.T) {
	in := "[gd_scene format=3]\n\n[node name=\"R\" type=\"Node\"]\n"
	if r := apply(t, in); r.Changed {
		t.Fatal("changed a clean file")
	}
}
