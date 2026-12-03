package parser

import (
	"testing"

	"github.com/mobiuscode-com/tscnlint/internal/lexer"
)

func parse(src string) *Result {
	b := []byte(src)
	return Parse(b, lexer.Lex(b))
}

func TestTagsAndRefs(t *testing.T) {
	r := parse(`[gd_scene format=3]
[ext_resource type="Texture2D" path="res://a.png" id="1_a"]
[node name="N" type="Sprite2D" parent="." instance=ExtResource("1_a") node_paths=PackedStringArray("t")]
texture = ExtResource("1_a")
shape = SubResource(7)
t = NodePath("../X:position")
arr = Array[ExtResource]([ExtResource("1_a")])
`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %v", r.Errors)
	}
	if len(r.Tags) != 3 {
		t.Fatalf("tags: %d", len(r.Tags))
	}
	var ext, sub, np int
	for _, ref := range r.Refs {
		switch ref.Kind {
		case ExtRef:
			ext++
		case SubRef:
			sub++
			if ref.ID != "7" {
				t.Errorf("numeric id: %q", ref.ID)
			}
		case NodePathRef:
			np++
		}
	}
	if ext != 3 || sub != 1 || np != 1 {
		t.Fatalf("refs ext=%d sub=%d np=%d", ext, sub, np)
	}
}

func TestOddPropertyKeys(t *testing.T) {
	r := parse("[resource]\n0:0/next_alternative_id = 8\n\"nodes/Animation 2/node\" = SubResource(\"13\")\nmetadata/_edit = {\n\"a\": [1, 2],\n\"b\": Vector2(1, 2)\n}\n")
	if len(r.Errors) != 0 {
		t.Fatal(r.Errors)
	}
	keys := []string{"0:0/next_alternative_id", "nodes/Animation 2/node", "metadata/_edit"}
	for i, p := range r.Tags[0].Props {
		if p.Key != keys[i] {
			t.Errorf("key %d: %q", i, p.Key)
		}
	}
}

func TestRecoversAtNextTag(t *testing.T) {
	r := parse("[a]\nx = Vector2(1,\n\n[b]\ny = 1\n")
	if len(r.Errors) != 1 {
		t.Fatalf("errors: %v", r.Errors)
	}
	if len(r.Tags) != 2 || len(r.Tags[1].Props) != 1 {
		t.Fatalf("tags after recovery: %+v", r.Tags)
	}
}

func TestErrors(t *testing.T) {
	for _, src := range []string{"[a", "[a b]", "x = 1\n", "[a]\nx = ]\n", "[a]\nx = \"abc\n", "[a]\nx = (1 2)\n", "[a] junk\n", "]\n"} {
		if r := parse(src); len(r.Errors) == 0 {
			t.Errorf("%q: no error", src)
		}
	}
}

func TestDirective(t *testing.T) {
	r := parse("; tscnlint:disable TL103,TL114\n[a]\n")
	ids := DirectiveFor(r.Comments, 2)
	if len(ids) != 2 || ids[0] != "TL103" || ids[1] != "TL114" {
		t.Fatalf("%v", ids)
	}
	if DirectiveFor(r.Comments, 5) != nil {
		t.Fatal("unexpected directive")
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"[gd_scene format=3]\n[node name=\"A\" type=\"B\"]\nx = {\"a\": [1, Vector2(1,2)]}\n", "[", "x = \"", "[a b=(", "\xEF\xBB\xBF[a]\r\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		Parse(b, lexer.Lex(b)) // must terminate without panicking
	})
}
