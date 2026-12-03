package rules

import (
	"fmt"

	"github.com/mobiuscode-com/tscnlint/internal/model"
	"github.com/mobiuscode-com/tscnlint/internal/parser"
)

func init() {
	register(parseError{Meta{"TL001", "parse-error", "file tokenizes: balanced brackets, closed strings, every line is a tag, property or comment", Error, false}})
	register(mergeMarkers{Meta{"TL002", "merge-markers", "no unresolved git conflict markers", Error, false}})
	register(header{Meta{"TL003", "header", "first tag is gd_scene/gd_resource with a supported format", Error, false}})
	register(sectionOrder{Meta{"TL004", "section-order", "tags follow ext_resource, sub_resource, node/resource, editable/connection", Warning, false}})
}

type parseError struct{ Meta }

func (r parseError) Check(_ *Context, f *model.File, emit func(Finding)) {
	for _, e := range f.Errors {
		emit(r.at(f, e.Pos, e.Msg, "a hand-resolved merge conflict often cuts a value in half; compare with the other branch"))
	}
}

type mergeMarkers struct{ Meta }

func (r mergeMarkers) Check(_ *Context, f *model.File, emit func(Finding)) {
	for _, p := range f.MergeMarkers {
		emit(r.at(f, p, "unresolved merge conflict marker", "resolve the conflict and remove the marker lines"))
	}
}

type header struct{ Meta }

func (r header) Check(_ *Context, f *model.File, emit func(Finding)) {
	want := "gd_scene"
	if f.Kind == model.Resource {
		want = "gd_resource"
	}
	if len(f.Tags) == 0 {
		emit(r.at(f, parser.Pos{Line: 1, Col: 1}, "file is empty; expected a ["+want+"] header"))
		return
	}
	first := f.Tags[0]
	if first.Name != want {
		emit(r.at(f, first.Pos, fmt.Sprintf("first tag is [%s], expected [%s]", first.Name, want), "the header line may have been lost in a merge"))
	} else {
		if _, ok := first.Attr("format"); !ok {
			emit(r.at(f, first.Pos, "header has no format attribute"))
		} else if f.Format != 3 && f.Format != 4 && f.Format != 2 {
			emit(r.at(f, first.Pos, fmt.Sprintf("unsupported format=%d (Godot 4 writes format=3 or 4)", f.Format)))
		}
	}
	for _, t := range f.Tags[1:] {
		if t.Name == "gd_scene" || t.Name == "gd_resource" {
			emit(r.at(f, t.Pos, fmt.Sprintf("duplicate [%s] header", t.Name), "the header was duplicated by a merge; keep only the first"))
		}
	}
}

type sectionOrder struct{ Meta }

func sectionRank(name string) int {
	switch name {
	case "ext_resource":
		return 1
	case "sub_resource":
		return 2
	case "resource", "node":
		return 3
	case "editable", "connection":
		return 4
	}
	return 0
}

func (r sectionOrder) Check(_ *Context, f *model.File, emit func(Finding)) {
	maxRank, maxName := 0, ""
	for _, t := range f.Tags {
		rk := sectionRank(t.Name)
		if rk == 0 {
			continue
		}
		if rk < maxRank {
			hint := "expected order: ext_resource, sub_resource, node/resource, editable/connection"
			// Deviation from the design table, found by running Godot 4.4.1
			// (tools/crosscheck.sh): its loader fails with "Unknown tag" when an
			// ext_resource or sub_resource follows a later section, so that is an
			// error. A node after a connection, or editable before connection, loads.
			if rk <= 2 {
				emit(r.atSev(f, Error, t.Pos, fmt.Sprintf("[%s] appears after [%s]; Godot refuses to load this file (Unknown tag)", t.Name, maxName), hint))
			} else {
				emit(r.at(f, t.Pos, fmt.Sprintf("[%s] appears after [%s]", t.Name, maxName), hint))
			}
			continue
		}
		maxRank, maxName = rk, t.Name
	}
}
