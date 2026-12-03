// Package parser turns the token stream into tags, properties and a light
// Variant AST. It is tolerant: syntax errors are collected and parsing resumes
// at the next line that starts a tag.
package parser

import (
	"fmt"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/lexer"
)

// Pos is a source position (1-based line and column).
type Pos struct{ Line, Col int }

// ValueKind classifies a Value.
type ValueKind int

const (
	VString ValueKind = iota
	VStringName
	VNodePath // ^"..." literal
	VNumber
	VIdent // true, false, null, inf, ...
	VCall  // Name(Args...) including typed arrays Array[T](...)
	VArray // [a, b]
	VDict  // { k: v }, Items = k1, v1, k2, v2...
)

// Value is a node of the light Variant AST.
type Value struct {
	Kind  ValueKind
	Pos   Pos
	Text  string  // string content, number text, identifier, or call name
	Items []Value // call args, array items, dict key/value pairs
}

// Attr is a key=value pair inside a tag header.
type Attr struct {
	Key string
	Val Value
	Pos Pos
}

// Prop is a `key = value` line below a tag.
type Prop struct {
	Key string
	Val Value
	Pos Pos
}

// Tag is `[name attrs...]` plus its property lines.
type Tag struct {
	Name    string
	Pos     Pos
	Attrs   []Attr
	Props   []Prop
	EndLine int // last line belonging to the tag
}

// Attr returns the value of the named header attribute.
func (t *Tag) Attr(key string) (Value, bool) {
	for _, a := range t.Attrs {
		if a.Key == key {
			return a.Val, true
		}
	}
	return Value{}, false
}

// Str returns a string-valued attribute, or "" and false.
func (t *Tag) Str(key string) (string, bool) {
	v, ok := t.Attr(key)
	if !ok || (v.Kind != VString && v.Kind != VStringName) {
		return "", false
	}
	return v.Text, true
}

// Prop returns the named property.
func (t *Tag) Prop(key string) (Prop, bool) {
	for _, p := range t.Props {
		if p.Key == key {
			return p, true
		}
	}
	return Prop{}, false
}

// RefKind distinguishes reference types found in values.
type RefKind int

const (
	ExtRef RefKind = iota
	SubRef
	NodePathRef
)

// Ref is an ExtResource(...), SubResource(...) or NodePath(...) occurrence.
type Ref struct {
	Kind   RefKind
	ID     string // resource id or node path
	Pos    Pos
	Tag    *Tag
	Key    string // attribute or property key it appears under
	IsAttr bool
}

// Error is a syntax error.
type Error struct {
	Pos Pos
	Msg string
}

// Comment is a `;` line comment.
type Comment struct {
	Pos  Pos
	Text string
}

// Result is everything the parser extracted from one file.
type Result struct {
	Tags     []*Tag
	Refs     []Ref
	Errors   []Error
	Comments []Comment
}

// Parse parses a token stream produced by lexer.Lex.
func Parse(src []byte, toks []lexer.Token) *Result {
	p := &parser{src: lexer.StripBOM(src), toks: toks, res: &Result{}}
	p.run()
	return p.res
}

type parser struct {
	src  []byte
	toks []lexer.Token
	i    int
	res  *Result
	cur  *Tag
	key  string
	attr bool
}

func (p *parser) tok() lexer.Token { return p.toks[p.i] }
func (p *parser) peekAt(n int) lexer.Token {
	if p.i+n >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.i+n]
}
func (p *parser) adv() lexer.Token {
	t := p.toks[p.i]
	if t.Kind != lexer.EOF {
		p.i++
	}
	return t
}
func pos(t lexer.Token) Pos { return Pos{t.Line, t.Col} }

func (p *parser) errf(t lexer.Token, format string, a ...any) {
	p.res.Errors = append(p.res.Errors, Error{pos(t), fmt.Sprintf(format, a...)})
}

// looksLikeTag reports whether the tokens at offset n begin a tag header:
// '[' at column 1 followed by an identifier and then ']' or `ident =`.
func (p *parser) looksLikeTag(n int) bool {
	t := p.peekAt(n)
	if t.Kind != lexer.LBrack || !t.BOL || t.Col != 1 {
		return false
	}
	if p.peekAt(n+1).Kind != lexer.Ident {
		return false
	}
	t2 := p.peekAt(n + 2)
	return t2.Kind == lexer.RBrack || t2.Kind == lexer.Ident && p.peekAt(n+3).Kind == lexer.Eq
}

// resync skips to the next token that starts a tag.
func (p *parser) resync() {
	for p.tok().Kind != lexer.EOF {
		if p.tok().Kind == lexer.LBrack && p.tok().BOL {
			return
		}
		p.adv()
	}
}

func (p *parser) endTag() {
	if p.cur != nil {
		p.cur.EndLine = p.toks[p.i-1].Line
	}
}

func (p *parser) run() {
	for {
		t := p.tok()
		switch t.Kind {
		case lexer.EOF:
			return
		case lexer.Newline:
			p.adv()
		case lexer.Comment:
			p.res.Comments = append(p.res.Comments, Comment{pos(t), t.Text})
			p.adv()
		case lexer.LBrack:
			if !t.BOL {
				p.errf(t, "unexpected '['")
				p.adv()
				p.resync()
				continue
			}
			p.parseTag()
		case lexer.RBrack, lexer.RParen, lexer.RBrace, lexer.Comma, lexer.Colon, lexer.Eq:
			p.errf(t, "unexpected %s, expected a tag or a property", t)
			p.adv()
			p.resync()
		default:
			p.parseProp()
		}
	}
}

func (p *parser) lineEnd() bool {
	k := p.tok().Kind
	return k == lexer.Newline || k == lexer.EOF || k == lexer.Comment
}

func (p *parser) parseTag() {
	open := p.adv()
	tag := &Tag{Pos: pos(open), EndLine: open.Line}
	p.cur = tag
	p.res.Tags = append(p.res.Tags, tag)
	p.attr = true
	defer func() { p.attr = false }()
	nt := p.tok()
	if nt.Kind != lexer.Ident {
		p.errf(nt, "expected tag name after '[', found %s", nt)
		p.resync()
		return
	}
	tag.Name = p.adv().Text
	for {
		t := p.tok()
		switch t.Kind {
		case lexer.RBrack:
			p.adv()
			if !p.lineEnd() {
				p.errf(p.tok(), "unexpected %s after tag", p.tok())
				p.resync()
			}
			p.endTag()
			return
		case lexer.Ident:
			p.adv()
			if p.tok().Kind != lexer.Eq {
				p.errf(p.tok(), "expected '=' after attribute %q, found %s", t.Text, p.tok())
				p.resync()
				return
			}
			p.adv()
			p.key = t.Text
			v, ok := p.value(false)
			if !ok {
				p.resync()
				return
			}
			tag.Attrs = append(tag.Attrs, Attr{t.Text, v, pos(t)})
		default:
			if t.Kind == lexer.Illegal {
				p.errf(t, "%s", t.Text)
			} else if t.Kind == lexer.Newline || t.Kind == lexer.EOF {
				p.errf(t, "unclosed tag: missing ']'")
			} else {
				p.errf(t, "unexpected %s in tag", t)
			}
			p.resync()
			return
		}
	}
}

// parseProp parses a `key = value` line. Keys may be identifiers, quoted
// strings or odd forms such as 0:0/next_alternative_id, so the key is taken
// as the raw source text up to the first '=' on the line.
func (p *parser) parseProp() {
	first := p.tok()
	j := p.i
	for p.toks[j].Kind != lexer.Eq && p.toks[j].Kind != lexer.Newline && p.toks[j].Kind != lexer.EOF && p.toks[j].Kind != lexer.Comment {
		j++
	}
	if p.toks[j].Kind != lexer.Eq {
		if first.Kind == lexer.Illegal {
			p.errf(first, "%s", first.Text)
		} else {
			p.errf(first, "expected 'key = value', found %s", first)
		}
		p.adv()
		p.resync()
		return
	}
	key := strings.TrimSpace(string(p.src[first.Off:p.toks[j].Off]))
	if j == p.i+1 && first.Kind == lexer.String {
		key = first.Text
	}
	if p.cur == nil {
		p.errf(first, "property %q outside any tag", key)
		p.resync()
		return
	}
	p.i = j + 1
	p.key = key
	v, ok := p.value(false)
	if !ok {
		p.resync()
		return
	}
	if !p.lineEnd() {
		p.errf(p.tok(), "unexpected %s after value of %q", p.tok(), key)
		p.resync()
		return
	}
	p.cur.Props = append(p.cur.Props, Prop{key, v, pos(first)})
	p.endTag()
}

// skipWS skips newlines and comments inside a container value.
func (p *parser) skipWS(nested bool) {
	if !nested {
		return
	}
	for p.tok().Kind == lexer.Newline || p.tok().Kind == lexer.Comment {
		p.adv()
	}
}

// value parses one Variant value. nested enables multi-line continuation.
func (p *parser) value(nested bool) (Value, bool) {
	p.skipWS(nested)
	t := p.tok()
	if nested && p.looksLikeTag(0) {
		p.errf(t, "unexpected tag inside a value; an enclosing bracket was never closed")
		return Value{}, false
	}
	v := Value{Pos: pos(t), Text: t.Text}
	switch t.Kind {
	case lexer.String:
		p.adv()
		v.Kind = VString
	case lexer.StringName:
		p.adv()
		v.Kind = VStringName
	case lexer.NodePath:
		p.adv()
		v.Kind = VNodePath
		p.addRef(NodePathRef, t.Text, v.Pos)
	case lexer.Number:
		p.adv()
		v.Kind = VNumber
	case lexer.Ident:
		p.adv()
		v.Kind = VIdent
		// typed array: Array[Type](...), Dictionary[K, V](...)
		if p.tok().Kind == lexer.LBrack && !p.tok().BOL {
			depth := 0
			for {
				c := p.tok()
				if c.Kind == lexer.EOF || c.Kind == lexer.Newline {
					p.errf(c, "unclosed type parameter list after %q", t.Text)
					return v, false
				}
				p.adv()
				if c.Kind == lexer.LBrack {
					depth++
				} else if c.Kind == lexer.RBrack {
					depth--
					if depth == 0 {
						break
					}
				}
			}
		}
		if p.tok().Kind == lexer.LParen {
			open := p.adv()
			v.Kind = VCall
			items, ok := p.list(lexer.RParen, open, true)
			v.Items = items
			if !ok {
				return v, false
			}
			p.noteCall(&v)
		}
	case lexer.LBrack:
		open := p.adv()
		v.Kind = VArray
		items, ok := p.list(lexer.RBrack, open, false)
		v.Items = items
		if !ok {
			return v, false
		}
	case lexer.LBrace:
		open := p.adv()
		v.Kind = VDict
		items, ok := p.list(lexer.RBrace, open, false)
		v.Items = items
		if !ok {
			return v, false
		}
	case lexer.Illegal:
		p.errf(t, "%s", t.Text)
		p.adv()
		return v, false
	default:
		p.errf(t, "expected a value, found %s", t)
		return v, false
	}
	return v, true
}

// list parses comma separated values (with optional `key: value` pairs, which
// are flattened) up to the closing token.
func (p *parser) list(closer lexer.Kind, open lexer.Token, call bool) ([]Value, bool) {
	var items []Value
	for {
		p.skipWS(true)
		t := p.tok()
		switch {
		case t.Kind == closer:
			p.adv()
			return items, true
		case t.Kind == lexer.EOF:
			p.errf(open, "unclosed %s opened here", open.Kind)
			return items, false
		case t.Kind == lexer.Comma:
			p.adv()
			continue
		case t.Kind == lexer.RParen || t.Kind == lexer.RBrack || t.Kind == lexer.RBrace:
			p.errf(t, "mismatched %s, expected closing for %s opened at line %d", t, open.Kind, open.Line)
			return items, false
		}
		v, ok := p.value(true)
		if !ok {
			return items, false
		}
		items = append(items, v)
		p.skipWS(true)
		if p.tok().Kind == lexer.Colon {
			p.adv()
			v2, ok := p.value(true)
			if !ok {
				return items, false
			}
			items = append(items, v2)
			p.skipWS(true)
		}
		nt := p.tok()
		if nt.Kind != lexer.Comma && nt.Kind != closer {
			if nt.Kind == lexer.EOF {
				p.errf(open, "unclosed %s opened here", open.Kind)
			} else {
				p.errf(nt, "expected ',' or closing bracket, found %s", nt)
			}
			return items, false
		}
	}
}

func (p *parser) addRef(k RefKind, id string, at Pos) {
	if p.cur == nil {
		return
	}
	p.res.Refs = append(p.res.Refs, Ref{Kind: k, ID: id, Pos: at, Tag: p.cur, Key: p.key, IsAttr: p.attr})
}

func (p *parser) noteCall(v *Value) {
	if len(v.Items) != 1 {
		return
	}
	a := v.Items[0]
	switch v.Text {
	case "ExtResource", "SubResource":
		if a.Kind != VString && a.Kind != VNumber && a.Kind != VStringName {
			return
		}
		k := ExtRef
		if v.Text == "SubResource" {
			k = SubRef
		}
		p.addRef(k, a.Text, v.Pos)
	case "NodePath":
		if a.Kind == VString {
			p.addRef(NodePathRef, a.Text, a.Pos)
		}
	}
}

// DirectiveFor returns rule ids/names disabled for a tag at line by a
// `; tscnlint:disable A,B` comment on the line directly above it.
func DirectiveFor(comments []Comment, line int) []string {
	for _, c := range comments {
		if c.Pos.Line != line-1 {
			continue
		}
		s := strings.TrimSpace(strings.TrimLeft(c.Text, "; "))
		if rest, ok := strings.CutPrefix(s, "tscnlint:disable"); ok {
			var ids []string
			for _, f := range strings.FieldsFunc(rest, func(r rune) bool { return r == ',' || r == ' ' }) {
				ids = append(ids, f)
			}
			if len(ids) == 0 {
				ids = []string{"*"}
			}
			return ids
		}
	}
	return nil
}
