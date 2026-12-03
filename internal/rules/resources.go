package rules

import (
	"fmt"
	"sort"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/model"
	"github.com/mobiuscode-com/tscnlint/internal/parser"
)

func init() {
	register(extIDDup{Meta{"TL101", "ext-id-duplicate", "each [ext_resource] id appears once", Error, false}})
	register(extRefUndefined{Meta{"TL102", "ext-ref-undefined", "every ExtResource(\"id\") has a matching [ext_resource]", Error, false}})
	register(extUnused{Meta{"TL103", "ext-unused", "every [ext_resource] is referenced at least once", Warning, false}})
	register(extTargetDup{Meta{"TL106", "ext-target-duplicate", "no two [ext_resource] share the same path or uid", Warning, false}})
	register(subIDDup{Meta{"TL111", "sub-id-duplicate", "each [sub_resource] id appears once", Error, false}})
	register(subRefUndefined{Meta{"TL112", "sub-ref-undefined", "every SubResource(\"id\") has a matching [sub_resource]", Error, false}})
	register(subRefOrder{Meta{"TL113", "sub-ref-order", "a SubResource inside a [sub_resource] refers to one declared earlier", Error, false}})
	register(subUnused{Meta{"TL114", "sub-unused", "every [sub_resource] is referenced", Warning, false}})
}

func refsOf(f *model.File, k parser.RefKind) map[string][]parser.Ref {
	m := map[string][]parser.Ref{}
	for _, r := range f.Refs {
		if r.Kind == k {
			m[r.ID] = append(m[r.ID], r)
		}
	}
	return m
}

type extIDDup struct{ Meta }

func (r extIDDup) Check(_ *Context, f *model.File, emit func(Finding)) {
	first := map[string]*model.ExtResource{}
	for _, e := range f.Ext {
		if e.ID == "" {
			emit(r.at(f, e.Pos, "[ext_resource] has no id"))
			continue
		}
		if p, ok := first[e.ID]; ok {
			emit(r.at(f, e.Pos, fmt.Sprintf("[ext_resource] id %s is also declared on line %d", q(e.ID), p.Pos.Line),
				"renumber one of them and update its ExtResource() references"))
			continue
		}
		first[e.ID] = e
	}
}

type extRefUndefined struct{ Meta }

func (r extRefUndefined) Check(_ *Context, f *model.File, emit func(Finding)) {
	declared := map[string]bool{}
	for _, e := range f.Ext {
		declared[e.ID] = true
	}
	used := refsOf(f, parser.ExtRef)
	var unused []string
	for _, e := range f.Ext {
		if len(used[e.ID]) == 0 {
			unused = append(unused, e.ID)
		}
	}
	sort.Strings(unused)
	hint := ""
	if len(unused) > 0 {
		hint = "declared but unused ids (renumbered?): " + strings.Join(unused, ", ")
	}
	for _, ref := range f.Refs {
		if ref.Kind == parser.ExtRef && !declared[ref.ID] {
			emit(r.at(f, ref.Pos, fmt.Sprintf("ExtResource(%s) has no [ext_resource id=%s]", q(ref.ID), q(ref.ID)), hint))
		}
	}
}

type extUnused struct{ Meta }

func (r extUnused) Check(_ *Context, f *model.File, emit func(Finding)) {
	used := refsOf(f, parser.ExtRef)
	for _, e := range f.Ext {
		if e.ID != "" && len(used[e.ID]) == 0 {
			emit(r.at(f, e.Pos, fmt.Sprintf("[ext_resource] %s (%s) is never referenced", q(e.ID), e.Path),
				"the usage may have been lost in a merge; Godot drops unused resources on next save"))
		}
	}
}

type extTargetDup struct{ Meta }

func (r extTargetDup) Check(_ *Context, f *model.File, emit func(Finding)) {
	byPath, byUID := map[string]*model.ExtResource{}, map[string]*model.ExtResource{}
	for _, e := range f.Ext {
		if e.Path != "" {
			if p, ok := byPath[e.Path]; ok {
				emit(r.at(f, e.Pos, fmt.Sprintf("path %s is already declared by id %s on line %d", q(e.Path), q(p.ID), p.Pos.Line),
					"merge the two entries and point all references at one id"))
				continue
			}
			byPath[e.Path] = e
		}
		if e.UID != "" {
			if p, ok := byUID[e.UID]; ok && (e.Path == "" || p.Path != e.Path) {
				emit(r.at(f, e.Pos, fmt.Sprintf("uid %s is already declared by id %s on line %d", q(e.UID), q(p.ID), p.Pos.Line)))
				continue
			}
			byUID[e.UID] = e
		}
	}
}

type subIDDup struct{ Meta }

func (r subIDDup) Check(_ *Context, f *model.File, emit func(Finding)) {
	first := map[string]*model.SubResource{}
	for _, s := range f.Subs {
		if p, ok := first[s.ID]; ok {
			emit(r.at(f, s.Pos, fmt.Sprintf("[sub_resource] id %s is also declared on line %d", q(s.ID), p.Pos.Line),
				"rename one of them and update its SubResource() references"))
			continue
		}
		first[s.ID] = s
	}
}

type subRefUndefined struct{ Meta }

func (r subRefUndefined) Check(_ *Context, f *model.File, emit func(Finding)) {
	declared := map[string]bool{}
	for _, s := range f.Subs {
		declared[s.ID] = true
	}
	for _, ref := range f.Refs {
		if ref.Kind == parser.SubRef && !declared[ref.ID] {
			emit(r.at(f, ref.Pos, fmt.Sprintf("SubResource(%s) has no [sub_resource id=%s]", q(ref.ID), q(ref.ID)),
				"the declaration block may have been dropped by a merge"))
		}
	}
}

type subRefOrder struct{ Meta }

func (r subRefOrder) Check(_ *Context, f *model.File, emit func(Finding)) {
	first := map[string]*model.SubResource{}
	for _, s := range f.Subs {
		if _, ok := first[s.ID]; !ok {
			first[s.ID] = s
		}
	}
	for _, ref := range f.Refs {
		if ref.Kind != parser.SubRef || ref.Tag.Name != "sub_resource" {
			continue
		}
		s, ok := first[ref.ID]
		if !ok {
			continue // TL112
		}
		if s.Tag == ref.Tag || s.Pos.Line > ref.Tag.Pos.Line {
			emit(r.at(f, ref.Pos, fmt.Sprintf("SubResource(%s) is declared on line %d, after its use on line %d", q(ref.ID), s.Pos.Line, ref.Pos.Line),
				"Godot refuses to load sub-resources stored out of order; move the declaration above"))
		}
	}
}

type subUnused struct{ Meta }

func (r subUnused) Check(_ *Context, f *model.File, emit func(Finding)) {
	used := refsOf(f, parser.SubRef)
	for _, s := range f.Subs {
		if len(used[s.ID]) == 0 {
			emit(r.at(f, s.Pos, fmt.Sprintf("[sub_resource] %s (%s) is never referenced", q(s.ID), s.Type),
				"the usage may have been lost in a merge"))
		}
	}
}
