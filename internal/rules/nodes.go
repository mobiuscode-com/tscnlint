package rules

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/model"
	"github.com/mobiuscode-com/tscnlint/internal/parser"
)

func init() {
	register(rootCount{Meta{"TL201", "root-count", "exactly one [node] without parent", Error, false}})
	register(parentMissing{Meta{"TL202", "parent-missing", "parent path names a node declared earlier in the file", Error, false}})
	register(nodeDup{Meta{"TL203", "node-duplicate", "no two nodes share a name under the same parent", Error, false}})
	register(uniqueIDDup{Meta{"TL204", "unique-id-duplicate", "each unique_id appears once", Error, false}})
	register(idPathMismatch{Meta{"TL205", "id-path-mismatch", "*_id_path / *_uid_path arrays match the unique ids of the named nodes", Warning, false}})
	register(instanceInvalid{Meta{"TL206", "instance-invalid", "instance= is an ExtResource of type PackedScene", Error, false}})
	register(editableMissing{Meta{"TL207", "editable-missing", "[editable path=...] names an existing node", Warning, false}})
	register(nodepathMissing{Meta{"TL208", "nodepath-missing", "NodePath values of node_paths properties resolve to a node", Warning, false}})
	register(connNodeMissing{Meta{"TL301", "connection-node-missing", "connection from/to name existing nodes", Error, false}})
	register(connDup{Meta{"TL302", "connection-duplicate", "no two connections share signal, from, to and method", Warning, false}})
	register(connMethodMissing{Meta{"TL303", "connection-method-missing", "connection target script defines the handler method", Warning, true}})
}

func isScene(f *model.File) bool { return f.Kind == model.Scene }

type rootCount struct{ Meta }

func (r rootCount) Check(_ *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) || f.Header == nil {
		return
	}
	var roots []*model.Node
	for _, n := range f.Nodes {
		if !n.HasParent {
			roots = append(roots, n)
		}
	}
	switch {
	case len(roots) == 0:
		emit(r.at(f, f.Header.Pos, "scene has no root node (a [node] without parent)", "the root node block may have been lost in a merge"))
	case len(roots) > 1:
		for _, n := range roots[1:] {
			emit(r.at(f, n.Pos, fmt.Sprintf("second root node %s; the root is already %s on line %d", q(n.Name), q(roots[0].Name), roots[0].Pos.Line)))
		}
	}
	if len(roots) > 0 && roots[0] != f.Nodes[0] {
		emit(r.at(f, f.Nodes[0].Pos, "the first [node] must be the root, but it has a parent"))
	}
}

type parentMissing struct{ Meta }

func (r parentMissing) Check(ctx *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) {
		return
	}
	avail := map[string]*model.Node{}
	all := nodeMap(f)
	for _, n := range f.Nodes {
		if n.HasParent && n.Parent != "." {
			switch resolvePath(ctx, f, avail, n.Parent, nil) {
			case resMissing:
				msg := fmt.Sprintf("node %s has parent %s, which is not declared before line %d", q(n.Name), q(n.Parent), n.Pos.Line)
				if later, ok := all[n.Parent]; ok {
					msg = fmt.Sprintf("node %s has parent %s, which is declared later on line %d", q(n.Name), q(n.Parent), later.Pos.Line)
					emit(r.at(f, n.Pos, msg, "Godot needs parents declared before their children"))
				} else {
					emit(r.at(f, n.Pos, msg, hintClosest(ctx, f, n.Parent, avail)))
				}
			case resUnknown:
				emit(r.atSev(f, Info, n.Pos, fmt.Sprintf("parent %s of node %s runs into a scene that cannot be loaded (missing file or imported model); not verified", q(n.Parent), q(n.Name))))
			}
		}
		if _, dup := avail[n.Path]; !dup {
			avail[n.Path] = n
		}
	}
}

type nodeDup struct{ Meta }

func (r nodeDup) Check(_ *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) {
		return
	}
	first := map[string]*model.Node{}
	for _, n := range f.Nodes {
		if !n.HasParent && n != f.Nodes[0] {
			continue // extra roots are TL201's business
		}
		if p, ok := first[n.Path]; ok {
			emit(r.at(f, n.Pos, fmt.Sprintf("node %s is already declared under the same parent on line %d", q(n.Name), p.Pos.Line),
				"both branches probably added the same node; keep one"))
			continue
		}
		first[n.Path] = n
	}
}

type uniqueIDDup struct{ Meta }

func (r uniqueIDDup) Check(_ *Context, f *model.File, emit func(Finding)) {
	first := map[int64]*model.Node{}
	for _, n := range f.Nodes {
		// Overrides (no type, no instance) reuse the id of the node they
		// override, and the same inner node recurs once per instance.
		if !n.HasUniqueID || n.Type == "" && !n.HasInstance {
			continue
		}
		if p, ok := first[n.UniqueID]; ok {
			emit(r.at(f, n.Pos, fmt.Sprintf("unique_id %d of node %s is also used by %s on line %d", n.UniqueID, q(n.Name), q(p.Name), p.Pos.Line)))
			continue
		}
		first[n.UniqueID] = n
	}
}

type idPathMismatch struct{ Meta }

// Heuristic: Godot's exact layout of these arrays is only partly documented
// (observed: an instanced child lists just the unique id of its direct parent
// inside the sub-scene). We therefore only flag an array when the named node
// is declared in this file and neither the full ancestor chain nor its last
// element matches.
func (r idPathMismatch) Check(_ *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) {
		return
	}
	byPath := nodeMap(f)
	check := func(tag *parser.Tag, key, nodePath string) {
		v, ok := tag.Attr(key)
		if !ok {
			return
		}
		ids, ok := model.IntList(v)
		if !ok || len(ids) == 0 {
			return
		}
		target, ok := byPath[nodePath]
		if !ok || !target.HasUniqueID {
			return
		}
		if ids[len(ids)-1] == target.UniqueID {
			return
		}
		// full chain of ancestors including the node itself, root excluded or included
		var chain []int64
		segs := strings.Split(nodePath, "/")
		if nodePath == "." {
			segs = nil
		}
		complete := true
		if root, ok := byPath["."]; ok && root.HasUniqueID {
			chain = append(chain, root.UniqueID)
		}
		for i := range segs {
			n, ok := byPath[strings.Join(segs[:i+1], "/")]
			if !ok || !n.HasUniqueID {
				complete = false
				break
			}
			chain = append(chain, n.UniqueID)
		}
		if complete && (equalIDs(ids, chain) || equalIDs(ids, chain[min(1, len(chain)):])) {
			return
		}
		if !complete {
			return
		}
		emit(r.at(f, v.Pos, fmt.Sprintf("%s %v does not match unique_id %d of %s", key, ids, target.UniqueID, q(nodePath)),
			"a node on the path was probably renamed or replaced on one branch"))
	}
	for _, n := range f.Nodes {
		if n.HasParent {
			check(n.Tag, "parent_id_path", n.Parent)
		}
		if n.HasOwner {
			check(n.Tag, "owner_uid_path", n.Owner)
		}
	}
	for _, c := range f.Conns {
		check(c.Tag, "from_uid_path", c.From)
		check(c.Tag, "to_uid_path", c.To)
	}
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type instanceInvalid struct{ Meta }

func (r instanceInvalid) Check(_ *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) {
		return
	}
	for _, n := range f.Nodes {
		if !n.HasInstance {
			continue
		}
		v, _ := n.Tag.Attr("instance")
		if n.InstanceID == "" {
			emit(r.at(f, v.Pos, fmt.Sprintf("node %s: instance= is not an ExtResource(...)", q(n.Name))))
			continue
		}
		e := f.ExtByID(n.InstanceID)
		if e == nil {
			continue // TL102
		}
		if e.Type != "PackedScene" {
			emit(r.at(f, v.Pos, fmt.Sprintf("node %s instances ExtResource(%s), declared on line %d with type %s instead of PackedScene", q(n.Name), q(n.InstanceID), e.Pos.Line, q(e.Type)),
				"the id may point at the wrong resource after renumbering"))
		}
	}
}

type editableMissing struct{ Meta }

func (r editableMissing) Check(ctx *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) {
		return
	}
	all := nodeMap(f)
	for _, e := range f.Edits {
		switch resolvePath(ctx, f, all, e.Path, nil) {
		case resMissing:
			emit(r.at(f, e.Pos, fmt.Sprintf("[editable] path %s names no node", q(e.Path)), hintClosest(ctx, f, e.Path, all)))
		case resUnknown:
			emit(r.atSev(f, Info, e.Pos, fmt.Sprintf("[editable] path %s runs into a scene that cannot be loaded (missing file or imported model); not verified", q(e.Path))))
		}
	}
}

type nodepathMissing struct{ Meta }

// relTarget evaluates a relative NodePath from the node at base.
// ok is false if it leaves the scene or is not a plain relative path.
func relTarget(base, np string) (string, bool) {
	if i := strings.IndexByte(np, ':'); i >= 0 {
		np = np[:i]
	}
	if np == "" || strings.HasPrefix(np, "/") || strings.HasPrefix(np, "%") || strings.Contains(np, "%") {
		return "", false
	}
	var stack []string
	if base != "." {
		stack = strings.Split(base, "/")
	}
	for _, s := range strings.Split(np, "/") {
		switch s {
		case ".", "":
		case "..":
			if len(stack) == 0 {
				return "", false
			}
			stack = stack[:len(stack)-1]
		default:
			stack = append(stack, s)
		}
	}
	if len(stack) == 0 {
		return ".", true
	}
	return strings.Join(stack, "/"), true
}

func (r nodepathMissing) Check(ctx *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) {
		return
	}
	all := nodeMap(f)
	owner := map[*parser.Tag]*model.Node{}
	for _, n := range f.Nodes {
		owner[n.Tag] = n
	}
	for _, ref := range f.Refs {
		if ref.Kind != parser.NodePathRef || ref.IsAttr {
			continue
		}
		n := owner[ref.Tag]
		if n == nil {
			continue
		}
		listed := false
		for _, k := range n.NodePaths {
			if k == ref.Key {
				listed = true
			}
		}
		if !listed {
			continue
		}
		target, ok := relTarget(n.Path, ref.ID)
		if !ok {
			continue
		}
		if resolvePath(ctx, f, all, target, nil) == resMissing {
			emit(r.at(f, ref.Pos, fmt.Sprintf("NodePath(%s) in %s of node %s resolves to %s, which does not exist", q(ref.ID), ref.Key, q(n.Name), q(target)), hintClosest(ctx, f, target, all)))
		}
	}
}

type connNodeMissing struct{ Meta }

func (r connNodeMissing) Check(ctx *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) {
		return
	}
	all := nodeMap(f)
	for _, c := range f.Conns {
		for _, side := range [...]struct{ attr, path string }{{"from", c.From}, {"to", c.To}} {
			switch resolvePath(ctx, f, all, side.path, nil) {
			case resMissing:
				emit(r.at(f, c.Pos, fmt.Sprintf("connection %s: %s=%s names no node", q(c.Signal), side.attr, q(side.path)), hintClosest(ctx, f, side.path, all)))
			case resUnknown:
				emit(r.atSev(f, Info, c.Pos, fmt.Sprintf("connection %s: %s=%s runs into a scene that cannot be loaded (missing file or imported model); not verified", q(c.Signal), side.attr, q(side.path))))
			}
		}
	}
}

type connDup struct{ Meta }

func (r connDup) Check(_ *Context, f *model.File, emit func(Finding)) {
	type key struct{ sig, from, to, method string }
	first := map[key]*model.Connection{}
	for _, c := range f.Conns {
		k := key{c.Signal, c.From, c.To, c.Method}
		if p, ok := first[k]; ok {
			emit(r.at(f, c.Pos, fmt.Sprintf("connection %s from %s to %s::%s is already declared on line %d", q(c.Signal), q(c.From), q(c.To), c.Method, p.Pos.Line)))
			continue
		}
		first[k] = c
	}
}

type connMethodMissing struct{ Meta }

func (r connMethodMissing) Check(ctx *Context, f *model.File, emit func(Finding)) {
	if !isScene(f) || ctx == nil || ctx.Proj == nil {
		return
	}
	all := nodeMap(f)
	for _, c := range f.Conns {
		n := all[cleanNodePath(c.To)]
		if n == nil || n.HasInstance {
			continue
		}
		p, ok := n.Tag.Prop("script")
		if !ok {
			continue
		}
		id, ok := model.RefID(p.Val, "ExtResource")
		if !ok {
			continue
		}
		e := f.ExtByID(id)
		if e == nil || !strings.HasSuffix(e.Path, ".gd") {
			continue
		}
		rel, ok := ResolvePath(f, e.Path)
		if !ok {
			continue
		}
		src, err := ctx.Proj.ReadFile(rel)
		if err != nil {
			continue
		}
		re := regexp.MustCompile(`(?m)^\s*(static\s+)?func\s+` + regexp.QuoteMeta(c.Method) + `\s*\(`)
		if !re.Match(src) {
			emit(r.at(f, c.Pos, fmt.Sprintf("connection %s: %s has no func %s(", q(c.Signal), e.Path, c.Method),
				"the handler may have been renamed in the script (inherited methods are not checked)"))
		}
	}
}
