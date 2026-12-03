package lexer

import "testing"

func kinds(src string) []Kind {
	var ks []Kind
	for _, t := range Lex([]byte(src)) {
		ks = append(ks, t.Kind)
	}
	return ks
}

func TestLexBasics(t *testing.T) {
	cases := []struct {
		src  string
		want []Kind
	}{
		{`[node name="A"]`, []Kind{LBrack, Ident, Ident, Eq, String, RBrack, EOF}},
		{"; c\n", []Kind{Comment, Newline, EOF}},
		{`a = &"x"`, []Kind{Ident, Eq, StringName, EOF}},
		{`a = ^"../x"`, []Kind{Ident, Eq, NodePath, EOF}},
		{`v = Vector2(-1.5e-3, 2)`, []Kind{Ident, Eq, Ident, LParen, Number, Comma, Number, RParen, EOF}},
		{`{ "k": -inf }`, []Kind{LBrace, String, Colon, Ident, RBrace, EOF}},
		{"\xEF\xBB\xBF[a]\r\n", []Kind{LBrack, Ident, RBrack, Newline, EOF}},
	}
	for _, c := range cases {
		got := kinds(c.src)
		if len(got) != len(c.want) {
			t.Errorf("%q: got %v want %v", c.src, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%q: token %d got %v want %v", c.src, i, got[i], c.want[i])
			}
		}
	}
}

func TestStringEscapesAndMultiline(t *testing.T) {
	toks := Lex([]byte("s = \"a\\\"b\nc\\n\\u0041\"\n"))
	if toks[2].Kind != String || toks[2].Text != "a\"b\nc\nA" {
		t.Fatalf("got %q (%v)", toks[2].Text, toks[2].Kind)
	}
}

func TestUnterminatedStringRecovers(t *testing.T) {
	toks := Lex([]byte("a = \"oops\n[node name=B]\n"))
	var bad, lbrack bool
	for _, tk := range toks {
		bad = bad || tk.Kind == Illegal
		lbrack = lbrack || tk.Kind == LBrack && tk.Line == 2
	}
	if !bad || !lbrack {
		t.Fatalf("expected Illegal token and a tag on line 2: %v", toks)
	}
}

func TestPositions(t *testing.T) {
	toks := Lex([]byte("\n  [a]"))
	if toks[1].Line != 2 || toks[1].Col != 3 || !toks[1].BOL {
		t.Fatalf("%+v", toks[1])
	}
}
