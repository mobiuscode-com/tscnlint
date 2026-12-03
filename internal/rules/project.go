package rules

import (
	"fmt"
	"sort"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/model"
)

func init() {
	register(extPathMissing{Meta{"TL104", "ext-path-missing", "ext_resource path resolves to an existing file", Error, false}})
	register(extUIDMismatch{Meta{"TL105", "ext-uid-mismatch", "ext_resource uid equals the uid of the file at path", Warning, false}})
	register(projectUIDDup{Meta{"TL121", "project-uid-duplicate", "no two files in the project claim the same uid", Error, false}})
}

// otherOwner returns a file other than rel that claims uid.
func otherOwner(ctx *Context, uid, rel string) string {
	for _, p := range ctx.Proj.FilesWithUID(uid) {
		if p != rel {
			return p
		}
	}
	return ""
}

type extPathMissing struct{ Meta }

func (r extPathMissing) Check(ctx *Context, f *model.File, emit func(Finding)) {
	if ctx == nil || ctx.Proj == nil {
		return
	}
	for _, e := range f.Ext {
		rel, ok := ResolvePath(f, e.Path)
		if !ok || ctx.Proj.Exists(rel) {
			continue
		}
		hint := ""
		if e.UID != "" {
			if o := otherOwner(ctx, e.UID, rel); o != "" {
				hint = fmt.Sprintf("uid %s now belongs to res://%s; update path", e.UID, o)
			}
		}
		emit(r.at(f, e.Pos, fmt.Sprintf("[ext_resource] %s: file %s does not exist", q(e.ID), q(e.Path)), hint))
	}
}

type extUIDMismatch struct{ Meta }

func (r extUIDMismatch) Check(ctx *Context, f *model.File, emit func(Finding)) {
	if ctx == nil || ctx.Proj == nil {
		return
	}
	for _, e := range f.Ext {
		if e.UID == "" {
			continue
		}
		rel, ok := ResolvePath(f, e.Path)
		if !ok {
			continue
		}
		if ctx.Proj.Exists(rel) {
			actual := ctx.Proj.UIDOfFile(rel)
			if actual == "" || actual == e.UID {
				continue
			}
			hint := ""
			if o := otherOwner(ctx, e.UID, rel); o != "" {
				hint = fmt.Sprintf("uid %s belongs to res://%s", e.UID, o)
			}
			emit(r.at(f, e.Pos, fmt.Sprintf("[ext_resource] %s: uid %s does not match %s of %s", q(e.ID), q(e.UID), q(actual), q(e.Path)), hint))
		} else if o := otherOwner(ctx, e.UID, rel); o != "" {
			emit(r.at(f, e.Pos, fmt.Sprintf("[ext_resource] %s: uid %s now belongs to res://%s, not %s", q(e.ID), q(e.UID), o, q(e.Path)),
				"the file was probably moved on the other branch; update path to res://"+o))
		}
	}
}

type projectUIDDup struct{ Meta }

func (r projectUIDDup) CheckProject(ctx *Context, files []*model.File, emit func(Finding)) {
	if ctx == nil || len(ctx.DuplicateUIDs) == 0 {
		return
	}
	checked := map[string]bool{}
	for _, f := range files {
		checked[f.Path] = true
	}
	uids := make([]string, 0, len(ctx.DuplicateUIDs))
	for u := range ctx.DuplicateUIDs {
		uids = append(uids, u)
	}
	sort.Strings(uids)
	for _, u := range uids {
		claimants := ctx.DuplicateUIDs[u]
		rel := false
		for _, c := range claimants {
			rel = rel || checked[c]
		}
		if !rel && !ctx.WholeProject {
			continue
		}
		for _, c := range claimants {
			if !checked[c] && !ctx.WholeProject {
				continue
			}
			var others []string
			for _, o := range claimants {
				if o != c {
					others = append(others, "res://"+o)
				}
			}
			emit(Finding{RuleID: r.id, Rule: r.name, Severity: r.sev, File: c, Line: 1, Col: 1,
				Message: fmt.Sprintf("uid %s is also claimed by %s", u, strings.Join(others, ", ")),
				Hint:    "a copied file kept its uid; delete the uid line (or .uid file) in the copy so Godot assigns a new one"})
		}
	}
}
