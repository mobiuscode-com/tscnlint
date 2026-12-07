package rules

import (
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/model"
	"github.com/mobiuscode-com/tscnlint/internal/parser"
)

// volatileAttrs lists tag attributes the editor rewrites by itself, so they
// say nothing about what a finding reports. load_steps is a resource counter
// Godot bumps whenever an [ext_resource] or [sub_resource] is added and drops
// again when the last one goes (docs/design.md: deprecated since 4.6), which
// would make every finding anchored to the header look like a new issue in
// GitLab. Attributes that carry meaning (format, uid, type) do stay in the
// anchor: TL121 reports on the header line and must keep them apart.
var volatileAttrs = map[string]bool{"load_steps": true}

// anchorAt describes the source a finding sits in: the enclosing tag with its
// attributes in source order, plus the property that starts on line. The
// gitlab reporter hashes it into the fingerprint, so it deliberately contains
// no line numbers, no columns and no volatile attributes: editing unrelated
// content above the finding must not make GitLab see a new issue. It returns
// "" when no tag covers line, for instance a finding on a conflict marker
// between two tags.
func anchorAt(f *model.File, line int) string {
	for _, t := range f.Tags {
		if line < t.Pos.Line || line > t.EndLine {
			continue
		}
		var b strings.Builder
		b.WriteString("tag:")
		b.WriteString(t.Name)
		for _, a := range t.Attrs {
			if volatileAttrs[a.Key] {
				continue
			}
			b.WriteString(" ")
			b.WriteString(a.Key)
			b.WriteString("=")
			writeValue(&b, a.Val)
		}
		for _, p := range t.Props {
			if p.Pos.Line != line {
				continue
			}
			b.WriteString(" prop:")
			b.WriteString(p.Key)
			b.WriteString("=")
			writeValue(&b, p.Val)
		}
		return b.String()
	}
	return ""
}

// writeValue renders a parsed value without any position information.
func writeValue(b *strings.Builder, v parser.Value) {
	b.WriteString(valueKind(v.Kind))
	b.WriteString("(")
	b.WriteString(v.Text)
	for _, it := range v.Items {
		b.WriteString(",")
		writeValue(b, it)
	}
	b.WriteString(")")
}

func valueKind(k parser.ValueKind) string {
	switch k {
	case parser.VString:
		return "string"
	case parser.VStringName:
		return "string_name"
	case parser.VNodePath:
		return "node_path"
	case parser.VNumber:
		return "number"
	case parser.VIdent:
		return "ident"
	case parser.VCall:
		return "call"
	case parser.VArray:
		return "array"
	case parser.VDict:
		return "dict"
	}
	return "unknown"
}
