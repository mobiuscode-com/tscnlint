// Package lexer tokenizes Godot text resource files (.tscn / .tres).
package lexer

import "fmt"

// Kind is a token kind.
type Kind int

const (
	EOF Kind = iota
	Newline
	Comment
	LBrack
	RBrack
	LParen
	RParen
	LBrace
	RBrace
	Eq
	Comma
	Colon
	Ident
	Number
	String     // "..."
	StringName // &"..."
	NodePath   // ^"..."
	Illegal    // stray character or unterminated string; Text holds the message
)

var kindNames = [...]string{"end of file", "newline", "comment", "'['", "']'", "'('", "')'", "'{'", "'}'", "'='", "','", "':'", "identifier", "number", "string", "string name", "node path", "invalid token"}

func (k Kind) String() string { return kindNames[k] }

// Token is one lexical token. Line and Col are 1-based; Col counts bytes.
type Token struct {
	Kind Kind
	Text string // decoded string content for strings, raw text otherwise
	Line int
	Col  int
	BOL  bool // first token on its line
	Off  int  // byte offset of the token start in the BOM-stripped source
	End  int  // byte offset just past the token
}

func (t Token) String() string {
	switch t.Kind {
	case Ident, Number:
		return fmt.Sprintf("%q", t.Text)
	case String, StringName, NodePath:
		return "string"
	case Illegal:
		return t.Text
	}
	return t.Kind.String()
}

// StripBOM removes a leading UTF-8 byte order mark.
func StripBOM(src []byte) []byte {
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		return src[3:]
	}
	return src
}

// Lex tokenizes src. It never fails: problems become Illegal tokens.
// A UTF-8 BOM is skipped; '\r' counts as whitespace.
func Lex(src []byte) []Token {
	src = StripBOM(src)
	l := &lexer{src: src, line: 1, col: 1, bol: true}
	for {
		t, ok := l.next()
		if !ok {
			break
		}
		t.End = l.pos
		l.out = append(l.out, t)
	}
	l.out = append(l.out, Token{Kind: EOF, Line: l.line, Col: l.col, BOL: l.bol, Off: l.pos, End: l.pos})
	return l.out
}

type lexer struct {
	src       []byte
	pos       int
	line, col int
	bol       bool
	out       []Token
}

func (l *lexer) advance() byte {
	c := l.src[l.pos]
	l.pos++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isIdentPart(c byte) bool {
	return isIdentStart(c) || isDigit(c) || c == '/' || c == '.' || c == '@'
}

func (l *lexer) next() (Token, bool) {
	// skip blanks
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == ' ' || c == '\t' || c == '\r' {
			l.advance()
			continue
		}
		break
	}
	if l.pos >= len(l.src) {
		return Token{}, false
	}
	c := l.src[l.pos]
	t := Token{Line: l.line, Col: l.col, BOL: l.bol, Off: l.pos}
	l.bol = false
	switch {
	case c == '\n':
		l.advance()
		t.Kind = Newline
		l.bol = true
	case c == ';':
		start := l.pos
		for l.pos < len(l.src) && l.src[l.pos] != '\n' {
			l.advance()
		}
		t.Kind, t.Text = Comment, string(l.src[start:l.pos])
	case c == '[':
		l.advance()
		t.Kind = LBrack
	case c == ']':
		l.advance()
		t.Kind = RBrack
	case c == '(':
		l.advance()
		t.Kind = LParen
	case c == ')':
		l.advance()
		t.Kind = RParen
	case c == '{':
		l.advance()
		t.Kind = LBrace
	case c == '}':
		l.advance()
		t.Kind = RBrace
	case c == '=':
		l.advance()
		t.Kind = Eq
	case c == ',':
		l.advance()
		t.Kind = Comma
	case c == ':':
		l.advance()
		t.Kind = Colon
	case c == '"':
		l.str(&t, String, 0)
	case (c == '&' || c == '^') && l.pos+1 < len(l.src) && l.src[l.pos+1] == '"':
		k := StringName
		if c == '^' {
			k = NodePath
		}
		l.str(&t, k, 1)
	case isDigit(c) || (c == '-' || c == '+' || c == '.') && l.pos+1 < len(l.src) && (isDigit(l.src[l.pos+1]) || l.src[l.pos+1] == '.'):
		start := l.pos
		l.advance()
		for l.pos < len(l.src) {
			d := l.src[l.pos]
			if isDigit(d) || d == '.' || d == '_' || d == 'x' || d >= 'a' && d <= 'f' || d >= 'A' && d <= 'F' {
				l.advance()
				continue
			}
			if (d == '-' || d == '+') && (l.src[l.pos-1] == 'e' || l.src[l.pos-1] == 'E') {
				l.advance()
				continue
			}
			break
		}
		t.Kind, t.Text = Number, string(l.src[start:l.pos])
	case c == '-' && l.pos+1 < len(l.src) && isIdentStart(l.src[l.pos+1]): // -inf
		start := l.pos
		l.advance()
		for l.pos < len(l.src) && isIdentPart(l.src[l.pos]) {
			l.advance()
		}
		t.Kind, t.Text = Ident, string(l.src[start:l.pos])
	case isIdentStart(c):
		start := l.pos
		for l.pos < len(l.src) && isIdentPart(l.src[l.pos]) {
			l.advance()
		}
		t.Kind, t.Text = Ident, string(l.src[start:l.pos])
	default:
		l.advance()
		t.Kind, t.Text = Illegal, fmt.Sprintf("unexpected character %q", rune(c))
	}
	return t, true
}

// str scans a string literal starting at the opening quote (after prefix bytes).
// On a missing closing quote it yields an Illegal token covering the rest of the
// opening line only, so that later tags in the file are still lexed.
func (l *lexer) str(t *Token, kind Kind, prefix int) {
	startPos, startLine, startCol := l.pos, l.line, l.col
	for i := 0; i < prefix; i++ {
		l.advance()
	}
	l.advance() // opening quote
	var buf []byte
	for l.pos < len(l.src) {
		c := l.advance()
		switch c {
		case '"':
			t.Kind, t.Text = kind, string(buf)
			return
		case '\\':
			if l.pos >= len(l.src) {
				break
			}
			e := l.advance()
			switch e {
			case 'n':
				buf = append(buf, '\n')
			case 't':
				buf = append(buf, '\t')
			case 'r':
				buf = append(buf, '\r')
			case 'u', 'U':
				n := 4
				if e == 'U' {
					n = 6
				}
				v, cnt := 0, 0
				for cnt < n && l.pos < len(l.src) && isHex(l.src[l.pos]) {
					v = v*16 + hexVal(l.advance())
					cnt++
				}
				buf = append(buf, string(rune(v))...)
			default:
				buf = append(buf, e)
			}
		default:
			buf = append(buf, c)
		}
	}
	// unterminated: rewind to the end of the opening line
	end := startPos
	for end < len(l.src) && l.src[end] != '\n' {
		end++
	}
	l.pos, l.line, l.col = end, startLine, startCol+(end-startPos)
	t.Kind, t.Text = Illegal, "unterminated string"
}

func isHex(c byte) bool { return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
func hexVal(c byte) int {
	switch {
	case isDigit(c):
		return int(c - '0')
	case c >= 'a':
		return int(c-'a') + 10
	}
	return int(c-'A') + 10
}
