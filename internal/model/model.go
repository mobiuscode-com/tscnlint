// Package model builds a typed scene/resource model from parsed tags.
package model

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/lexer"
	"github.com/mobiuscode-com/tscnlint/internal/parser"
)

type Pos = parser.Pos

// Kind of file.
type Kind int

const (
	Scene Kind = iota
	Resource
)

type ExtResource struct {
	Tag                 *parser.Tag
	ID, Type, UID, Path string
	Pos                 Pos
}

type SubResource struct {
	Tag      *parser.Tag
	ID, Type string
	Pos      Pos
	Index    int // index into File.Tags
}

type Node struct {
	Tag         *parser.Tag
	Name        string
	Type        string
	Parent      string // as written; valid when HasParent
	HasParent   bool
	InstanceID  string // ExtResource id of instance=, if any
	HasInstance bool
	Placeholder bool
	Owner       string
	HasOwner    bool
	UniqueID    int64
	HasUniqueID bool
	NodePaths   []string // property names listed in node_paths
	Path        string   // computed path relative to root: "." for root
	Pos         Pos
	Index       int // index into File.Tags
}

type Connection struct {
	Tag                      *parser.Tag
	Signal, From, To, Method string
	Pos                      Pos
}

type Editable struct {
	Tag  *parser.Tag
	Path string
	Pos  Pos
}

// File is a parsed .tscn / .tres.
type File struct {
	Path    string // path relative to the project root, slash separated
	AbsPath string
	Kind    Kind

	Tags         []*parser.Tag
	Refs         []parser.Ref
	Errors       []parser.Error
	Comments     []parser.Comment
	MergeMarkers []Pos // lines starting with a conflict marker

	Header      *parser.Tag
	Format      int
	UID         string
	ScriptClass string

	Ext          []*ExtResource
	Subs         []*SubResource
	Nodes        []*Node
	Conns        []*Connection
	Edits        []*Editable
	MainResource *parser.Tag // [resource] in .tres
}

var markerRe = regexp.MustCompile(`^((<<<<<<<|>>>>>>>|\|\|\|\|\|\|\|)(\s|$)|=======\s*$)`)

// Parse builds a File from raw bytes. relPath is stored in File.Path.
func Parse(relPath string, src []byte) *File {
	f := &File{Path: filepath.ToSlash(relPath)}
	if strings.HasSuffix(strings.ToLower(relPath), ".tres") {
		f.Kind = Resource
	}
	// Blank out conflict marker lines so they cannot disturb the lexer
	// (their text may contain stray quotes), preserving line numbers.
	clean := src
	if len(clean) >= 3 && clean[0] == 0xEF && clean[1] == 0xBB && clean[2] == 0xBF {
		clean = clean[3:]
	}
	line, start := 1, 0
	var cp []byte
	for i := 0; i <= len(clean); i++ {
		if i == len(clean) || clean[i] == '\n' {
			l := clean[start:i]
			if markerRe.Match(bytes.TrimRight(l, "\r")) {
				f.MergeMarkers = append(f.MergeMarkers, Pos{Line: line, Col: 1})
				if cp == nil {
					cp = append([]byte(nil), clean...)
				}
				for j := start; j < i; j++ {
					if cp[j] != '\r' {
						cp[j] = ' '
					}
				}
			}
			line++
			start = i + 1
		}
	}
	if cp != nil {
		clean = cp
	}
	res := parser.Parse(clean, lexer.Lex(clean))
	f.Tags, f.Refs, f.Errors, f.Comments = res.Tags, res.Refs, res.Errors, res.Comments
	f.build()
	return f
}

func intAttr(t *parser.Tag, key string) (int64, bool) {
	v, ok := t.Attr(key)
	if !ok || v.Kind != parser.VNumber {
		return 0, false
	}
	n, err := strconv.ParseInt(v.Text, 10, 64)
	return n, err == nil
}

// strList returns string items of a PackedStringArray(...) or [..] value.
func strList(v parser.Value) []string {
	var out []string
	for _, it := range v.Items {
		if it.Kind == parser.VString || it.Kind == parser.VStringName {
			out = append(out, it.Text)
		}
	}
	return out
}

// RefID returns the id of an ExtResource("id") call value.
func RefID(v parser.Value, fn string) (string, bool) {
	if v.Kind == parser.VCall && v.Text == fn && len(v.Items) == 1 {
		return v.Items[0].Text, true
	}
	return "", false
}

// IntList returns the integer items of a Packed*Array(...) value.
func IntList(v parser.Value) ([]int64, bool) {
	if v.Kind != parser.VCall {
		return nil, false
	}
	var out []int64
	for _, it := range v.Items {
		n, err := strconv.ParseInt(it.Text, 10, 64)
		if it.Kind != parser.VNumber || err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

func (f *File) build() {
	for i, t := range f.Tags {
		str := func(k string) string { s, _ := t.Str(k); return s }
		pos := t.Pos
		switch t.Name {
		case "gd_scene", "gd_resource":
			if i == 0 {
				f.Header = t
				if n, ok := intAttr(t, "format"); ok {
					f.Format = int(n)
				}
				f.UID = str("uid")
			}
		case "ext_resource":
			e := &ExtResource{Tag: t, Type: str("type"), UID: str("uid"), Path: str("path"), Pos: pos}
			if v, ok := t.Attr("id"); ok {
				e.ID = v.Text
			}
			f.Ext = append(f.Ext, e)
		case "sub_resource":
			s := &SubResource{Tag: t, Type: str("type"), Pos: pos, Index: i}
			if v, ok := t.Attr("id"); ok {
				s.ID = v.Text
			}
			f.Subs = append(f.Subs, s)
		case "resource":
			if f.MainResource == nil {
				f.MainResource = t
			}
		case "node":
			n := &Node{Tag: t, Name: str("name"), Type: str("type"), Pos: pos, Index: i}
			if p, ok := t.Str("parent"); ok {
				n.Parent, n.HasParent = p, true
			}
			if v, ok := t.Attr("instance"); ok {
				n.HasInstance = true
				if id, ok := RefID(v, "ExtResource"); ok {
					n.InstanceID = id
				}
			}
			_, n.Placeholder = t.Attr("instance_placeholder")
			if o, ok := t.Str("owner"); ok {
				n.Owner, n.HasOwner = o, true
			}
			n.UniqueID, n.HasUniqueID = intAttr(t, "unique_id")
			if v, ok := t.Attr("node_paths"); ok {
				n.NodePaths = strList(v)
			}
			if !n.HasParent {
				n.Path = "."
			} else if n.Parent == "." {
				n.Path = n.Name
			} else {
				n.Path = n.Parent + "/" + n.Name
			}
			f.Nodes = append(f.Nodes, n)
		case "connection":
			f.Conns = append(f.Conns, &Connection{Tag: t, Signal: str("signal"), From: str("from"), To: str("to"), Method: str("method"), Pos: pos})
		case "editable":
			f.Edits = append(f.Edits, &Editable{Tag: t, Path: str("path"), Pos: pos})
		}
	}
}

// ExtByID returns the first ext_resource with the id.
func (f *File) ExtByID(id string) *ExtResource {
	for _, e := range f.Ext {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// Suppressed reports whether rule (id or name) is disabled for the tag that starts at line.
func (f *File) Suppressed(line int, id, name string) bool {
	for _, d := range parser.DirectiveFor(f.Comments, line) {
		if d == "*" || strings.EqualFold(d, id) || d == name {
			return true
		}
	}
	return false
}
