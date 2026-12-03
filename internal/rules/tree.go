package rules

import (
	"path"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/model"
)

// resolution of a node path inside a scene
type resKind int

const (
	resFound resKind = iota
	resMissing
	resUnknown // path crosses a scene that cannot be loaded
)

// resolvePath looks up a node path (relative to the scene root) in f, using
// only the nodes in avail (path -> node). When the path runs into an instanced
// node or the root inherits another scene, the referenced scene is loaded
// through ctx.Proj and the remainder is resolved there. Without a project the
// answer is resUnknown.
func resolvePath(ctx *Context, f *model.File, avail map[string]*model.Node, p string, seen map[string]bool) resKind {
	p = cleanNodePath(p)
	if p == "." {
		return resFound
	}
	if _, ok := avail[p]; ok {
		return resFound
	}
	segs := strings.Split(p, "/")
	result := resMissing
	try := func(n *model.Node, rest string) {
		sub := instanceScene(ctx, f, n)
		if sub == nil {
			result = merge(result, resUnknown)
			return
		}
		if seen[sub.Path] {
			return
		}
		seen2 := map[string]bool{sub.Path: true}
		for k := range seen {
			seen2[k] = true
		}
		result = merge(result, resolvePath(ctx, sub, nodeMap(sub), rest, seen2))
	}
	// path passes through an instanced node declared in this file
	for k := len(segs) - 1; k >= 1; k-- {
		prefix := strings.Join(segs[:k], "/")
		if n, ok := avail[prefix]; ok && n.HasInstance {
			try(n, strings.Join(segs[k:], "/"))
			if result != resMissing {
				return result
			}
		}
	}
	// root inherits another scene: the whole path lives there
	if n, ok := avail["."]; ok && n.HasInstance {
		try(n, p)
	}
	return result
}

// merge combines alternative resolutions: found wins, then unknown.
func merge(a, b resKind) resKind {
	if a == resFound || b == resFound {
		return resFound
	}
	if a == resUnknown || b == resUnknown {
		return resUnknown
	}
	return resMissing
}

func nodeMap(f *model.File) map[string]*model.Node {
	m := make(map[string]*model.Node, len(f.Nodes))
	for _, n := range f.Nodes {
		if _, dup := m[n.Path]; !dup {
			m[n.Path] = n
		}
	}
	return m
}

func cleanNodePath(p string) string {
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return "."
	}
	return p
}

// instanceScene loads the scene instanced by n (instance=ExtResource(...)).
func instanceScene(ctx *Context, f *model.File, n *model.Node) *model.File {
	if ctx == nil || ctx.Proj == nil || !n.HasInstance || n.InstanceID == "" {
		return nil
	}
	e := f.ExtByID(n.InstanceID)
	if e == nil {
		return nil
	}
	rel, ok := ResolvePath(f, e.Path)
	if !ok || !ctx.Proj.Exists(rel) {
		return nil
	}
	return ctx.Proj.Scene(rel)
}

// ResolvePath maps an ext_resource path to a project-relative path.
// res:// is relative to the project root, anything else to the file's folder.
func ResolvePath(f *model.File, p string) (string, bool) {
	var rel string
	switch {
	case strings.HasPrefix(p, "res://"):
		rel = path.Clean(strings.TrimPrefix(p, "res://"))
	case strings.Contains(p, "://") || p == "":
		return "", false
	default:
		rel = path.Join(path.Dir(f.Path), p)
	}
	if rel == ".." || strings.HasPrefix(rel, "../") || rel == "." {
		return "", false
	}
	return rel, true
}

func lastSeg(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// closestPath suggests the existing path that most resembles target, or "".
// Candidates must have a last segment within Levenshtein distance 3.
func closestPath(target string, cands []string) string {
	best, bestD := "", 1<<30
	ts := lastSeg(target)
	for _, c := range cands {
		if c == "." || c == target {
			continue
		}
		if lev(ts, lastSeg(c)) > 3 {
			continue
		}
		if d := lev(target, c); d < bestD || d == bestD && c < best {
			best, bestD = c, d
		}
	}
	return best
}

func lev(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// candidatePaths lists node paths of f, including those inside instanced and
// inherited scenes (loaded through ctx.Proj), as seen from f's root.
func candidatePaths(ctx *Context, f *model.File, avail map[string]*model.Node, prefix string, depth int, seen map[string]bool) []string {
	var out []string
	join := func(p string) string {
		if prefix == "" {
			return p
		}
		return prefix + "/" + p
	}
	for p, n := range avail {
		if p != "." {
			out = append(out, join(p))
		}
		if depth <= 0 || !n.HasInstance {
			continue
		}
		sub := instanceScene(ctx, f, n)
		if sub == nil || seen[sub.Path] {
			continue
		}
		seen2 := map[string]bool{sub.Path: true}
		for k := range seen {
			seen2[k] = true
		}
		subPrefix := join(p)
		if p == "." {
			subPrefix = prefix // inherited scene: paths are relative to the same root
		}
		out = append(out, candidatePaths(ctx, sub, nodeMap(sub), subPrefix, depth-1, seen2)...)
	}
	return out
}

// hintClosest suggests the most similar existing path, looking into
// instanced and inherited scenes as well.
func hintClosest(ctx *Context, f *model.File, target string, avail map[string]*model.Node) string {
	cands := candidatePaths(ctx, f, avail, "", 3, map[string]bool{f.Path: true})
	if c := closestPath(target, cands); c != "" {
		return "closest match: " + q(c)
	}
	return ""
}
