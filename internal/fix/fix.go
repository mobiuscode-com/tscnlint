// Package fix applies the safe automatic fixes of `tscnlint --fix`:
//
//   - remove [ext_resource] / [sub_resource] blocks that nothing references
//     (TL103, TL114), repeated until nothing more becomes unused;
//   - collapse duplicate [ext_resource] ids (TL101): declarations that are
//     identical are merged, different ones are renumbered and the references
//     rewritten, but only if every reference can be attributed to exactly one
//     declaration (see attribute).
//
// Everything else stays report-only. Files with syntax errors or merge
// markers are never touched, and an edit whose target text cannot be found
// exactly where the parser saw it is skipped.
package fix

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/model"
	"github.com/mobiuscode-com/tscnlint/internal/parser"
)

// Result of fixing one file.
type Result struct {
	Src     []byte // new content (identical to the input if nothing changed)
	Changed bool
	Applied []string // human-readable list of fixes
	Skipped []string // problems that could not be fixed safely
}

const maxPasses = 10

// Apply fixes src, the content of the file at project-relative path rel.
func Apply(rel string, src []byte) Result {
	res := Result{Src: src}
	cur := src
	for pass := 0; pass < maxPasses; pass++ {
		f := model.Parse(rel, cur)
		if len(f.Errors) > 0 || len(f.MergeMarkers) > 0 || f.Format == 2 {
			if pass == 0 && (len(f.Errors) > 0 || len(f.MergeMarkers) > 0) {
				res.Skipped = append(res.Skipped, "file has syntax errors or merge markers; not touched")
			}
			break
		}
		p := plan{f: f}
		p.dupExt()
		if len(p.edits) == 0 {
			p.unusedExt()
			p.unusedSub()
		}
		res.Skipped = appendNew(res.Skipped, p.skipped)
		if len(p.edits) == 0 {
			break
		}
		next, ok := render(cur, p.edits)
		if !ok || bytes.Equal(next, cur) {
			res.Skipped = append(res.Skipped, "an edit did not match the source text; stopped")
			break
		}
		cur = next
		res.Applied = append(res.Applied, p.applied...)
	}
	res.Src = cur
	res.Changed = !bytes.Equal(cur, src)
	return res
}

func appendNew(dst, add []string) []string {
	for _, a := range add {
		found := false
		for _, d := range dst {
			found = found || d == a
		}
		if !found {
			dst = append(dst, a)
		}
	}
	return dst
}

type edit struct {
	line     int    // 1-based
	del      int    // delete this many lines starting at line (0: replace inside the line)
	col      int    // 1-based byte column where old starts (replace)
	old, new string // replace old by new in the line
	alt      string // accepted instead of old if old is not found
}

type plan struct {
	f       *model.File
	edits   []edit
	applied []string
	skipped []string
}

func (p *plan) deleteTag(t *parser.Tag) {
	n := t.EndLine - t.Pos.Line + 1
	p.edits = append(p.edits, edit{line: t.Pos.Line, del: n})
}

// unusedExt removes [ext_resource] blocks without references.
func (p *plan) unusedExt() {
	used := map[string]bool{}
	for _, r := range p.f.Refs {
		if r.Kind == parser.ExtRef {
			used[r.ID] = true
		}
	}
	for _, e := range p.f.Ext {
		if e.ID != "" && !used[e.ID] {
			p.deleteTag(e.Tag)
			p.applied = append(p.applied, fmt.Sprintf("removed unused [ext_resource] %q (line %d)", e.ID, e.Pos.Line))
		}
	}
}

// unusedSub removes [sub_resource] blocks without references. A block that is
// only referenced from other unused blocks becomes unused in the next pass.
func (p *plan) unusedSub() {
	seen := map[string]int{}
	for _, s := range p.f.Subs {
		seen[s.ID]++
	}
	used := map[string]bool{}
	for _, r := range p.f.Refs {
		if r.Kind == parser.SubRef {
			used[r.ID] = true
		}
	}
	for _, s := range p.f.Subs {
		if used[s.ID] || seen[s.ID] != 1 {
			continue
		}
		p.deleteTag(s.Tag)
		p.applied = append(p.applied, fmt.Sprintf("removed unused [sub_resource] %q (line %d)", s.ID, s.Pos.Line))
	}
}

func sameTarget(a, b *model.ExtResource) bool {
	return a.Type == b.Type && a.Path == b.Path && a.UID == b.UID
}

// dupExt handles TL101.
func (p *plan) dupExt() {
	groups := map[string][]*model.ExtResource{}
	var order []string
	for _, e := range p.f.Ext {
		if e.ID == "" {
			continue
		}
		if _, ok := groups[e.ID]; !ok {
			order = append(order, e.ID)
		}
		groups[e.ID] = append(groups[e.ID], e)
	}
	taken := map[string]bool{}
	for id := range groups {
		taken[id] = true
	}
	for _, id := range order {
		decls := groups[id]
		if len(decls) < 2 {
			continue
		}
		// 1. merge declarations with the same type, path and uid
		var distinct []*model.ExtResource
		for _, d := range decls {
			dup := false
			for _, k := range distinct {
				if sameTarget(k, d) {
					dup = true
				}
			}
			if dup {
				p.deleteTag(d.Tag)
				p.applied = append(p.applied, fmt.Sprintf("removed duplicate [ext_resource] %q on line %d (identical to an earlier declaration)", id, d.Pos.Line))
				continue
			}
			distinct = append(distinct, d)
		}
		if len(distinct) < 2 {
			continue
		}
		// 2. different targets share the id: renumber if every use is attributable
		var uses []parser.Ref
		for _, r := range p.f.Refs {
			if r.Kind == parser.ExtRef && r.ID == id {
				uses = append(uses, r)
			}
		}
		owner := make([]*model.ExtResource, len(uses))
		ok := true
		for i, u := range uses {
			owner[i] = attribute(u, distinct)
			if owner[i] == nil {
				ok = false
				p.skipped = append(p.skipped, fmt.Sprintf("ext id %q is declared %d times with different targets and the use on line %d cannot be attributed to one of them; fix by hand", id, len(distinct), u.Pos.Line))
				break
			}
		}
		if !ok {
			continue
		}
		var pending []edit
		for _, d := range distinct[1:] {
			nid := newID(id, d, taken)
			taken[nid] = true
			pending = append(pending, edit{line: d.Pos.Line, col: 1, old: `id="` + id + `"`, alt: `id=` + id, new: `id="` + nid + `"`})
			for i, u := range uses {
				if owner[i] == d {
					pending = append(pending, edit{line: u.Pos.Line, col: u.Pos.Col, old: `"` + id + `"`, new: `"` + nid + `"`})
				}
			}
			p.applied = append(p.applied, fmt.Sprintf("renumbered [ext_resource] %q on line %d (%s) to %q", id, d.Pos.Line, d.Path, nid))
		}
		p.edits = append(p.edits, pending...)
	}
}

// attribute decides which declaration a reference belongs to, using only what
// the file format guarantees about the referencing slot: instance= takes a
// PackedScene and the script property takes a Script. A slot that fits
// exactly one declaration is unambiguous; anything else is not.
func attribute(u parser.Ref, decls []*model.ExtResource) *model.ExtResource {
	fits := func(d *model.ExtResource) bool {
		switch {
		case u.IsAttr && u.Key == "instance" && u.Tag.Name == "node":
			return d.Type == "PackedScene"
		case !u.IsAttr && u.Key == "script":
			return strings.HasSuffix(d.Type, "Script")
		}
		return false
	}
	var hit *model.ExtResource
	for _, d := range decls {
		if fits(d) {
			if hit != nil {
				return nil
			}
			hit = d
		}
	}
	return hit
}

var numRe = regexp.MustCompile(`^\d+$`)
var prefixRe = regexp.MustCompile(`^(\d+)_`)

// newID makes an id in Godot's style ("<n>_<5 chars>"), or a plain number for
// old numeric ids, that is not in taken.
func newID(old string, d *model.ExtResource, taken map[string]bool) string {
	maxN := 0
	for id := range taken {
		if numRe.MatchString(id) {
			n, _ := strconv.Atoi(id)
			maxN = max(maxN, n)
		} else if m := prefixRe.FindStringSubmatch(id); m != nil {
			n, _ := strconv.Atoi(m[1])
			maxN = max(maxN, n)
		}
	}
	if numRe.MatchString(old) {
		return strconv.Itoa(maxN + 1)
	}
	h := fnv.New32a()
	h.Write([]byte(d.Path + d.UID + d.Type))
	suffix := strconv.FormatUint(uint64(h.Sum32()), 36)
	for len(suffix) < 5 {
		suffix = "0" + suffix
	}
	for n := maxN + 1; ; n++ {
		id := fmt.Sprintf("%d_%s", n, suffix[:5])
		if !taken[id] {
			return id
		}
	}
}

// render applies the edits to src, keeping line endings and BOM. ok is false
// if an edit's old text is not where expected.
func render(src []byte, edits []edit) ([]byte, bool) {
	bom := []byte(nil)
	body := src
	if bytes.HasPrefix(body, []byte{0xEF, 0xBB, 0xBF}) {
		bom, body = body[:3], body[3:]
	}
	lines := bytes.SplitAfter(body, []byte("\n"))
	del := make([]bool, len(lines)+1)
	repl := map[int][]edit{}
	for _, e := range edits {
		if e.line < 1 || e.line > len(lines) {
			return nil, false
		}
		if e.del > 0 {
			for i := 0; i < e.del; i++ {
				del[e.line+i] = true
			}
			// a block that sat alone between two blank lines takes one of them along
			prev, next := e.line-1, e.line+e.del
			if prev >= 1 && len(bytes.TrimSpace(lines[prev-1])) == 0 && next <= len(lines) && len(bytes.TrimSpace(lines[next-1])) == 0 {
				del[next] = true
			}
			continue
		}
		repl[e.line] = append(repl[e.line], e)
	}
	var out bytes.Buffer
	out.Write(bom)
	for i, l := range lines {
		n := i + 1
		if del[n] {
			continue
		}
		if es := repl[n]; len(es) > 0 {
			sort.Slice(es, func(a, b int) bool { return es[a].col > es[b].col })
			s := string(l)
			for _, e := range es {
				start := e.col - 1
				if start < 0 || start > len(s) {
					return nil, false
				}
				idx := strings.Index(s[start:], e.old)
				if idx < 0 && e.alt != "" {
					if j := strings.Index(s[start:], e.alt); j >= 0 {
						s = s[:start+j] + e.new + s[start+j+len(e.alt):]
						continue
					}
				}
				if idx < 0 {
					// numeric ids appear bare: ExtResource(1)
					if bare := strings.Trim(e.old, `"`); numRe.MatchString(bare) {
						idx = strings.Index(s[start:], "("+bare+")")
						if idx >= 0 {
							s = s[:start+idx+1] + e.new + s[start+idx+1+len(bare):]
							continue
						}
					}
					return nil, false
				}
				s = s[:start+idx] + e.new + s[start+idx+len(e.old):]
			}
			l = []byte(s)
		}
		out.Write(l)
	}
	return out.Bytes(), true
}
