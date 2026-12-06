package rules

import (
	"fmt"
	"sort"

	"github.com/mobiuscode-com/tscnlint/internal/model"
)

// Settings customize which rules run and at which severity.
type Settings struct {
	Off      map[string]bool     // rule id -> disabled
	Enabled  map[string]bool     // rule id -> explicitly enabled (opt-in rules)
	Severity map[string]Severity // rule id -> override
}

// NewSettings returns empty settings.
func NewSettings() *Settings {
	return &Settings{Off: map[string]bool{}, Enabled: map[string]bool{}, Severity: map[string]Severity{}}
}

func (s *Settings) active(d Describer) bool {
	id := d.ID()
	if s.Off[id] {
		return false
	}
	return !d.OptIn() || s.Enabled[id] || hasKey(s.Severity, id)
}

func hasKey(m map[string]Severity, k string) bool { _, ok := m[k]; return ok }

// Run lints files and returns sorted, filtered findings.
func Run(ctx *Context, files []*model.File, set *Settings) []Finding {
	if set == nil {
		set = NewSettings()
	}
	var out []Finding
	emit := func(f Finding) { out = append(out, f) }
	var fileRules []Rule
	var projRules []ProjectRule
	for _, d := range All() {
		if !set.active(d) {
			continue
		}
		switch r := d.(type) {
		case Rule:
			fileRules = append(fileRules, r)
		case ProjectRule:
			projRules = append(projRules, r)
		}
	}
	var checked []*model.File
	for _, f := range files {
		if f.Format == 2 {
			emit(Finding{RuleID: "TL003", Rule: "header", Severity: Info, File: f.Path, Line: 1, Col: 1,
				Message: "Godot 3 file (format=2); skipped"})
			continue
		}
		checked = append(checked, f)
		for _, r := range fileRules {
			r.Check(ctx, f, emit)
		}
	}
	for _, r := range projRules {
		r.CheckProject(ctx, checked, emit)
	}
	byPath := map[string]*model.File{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	res := out[:0]
	for _, fd := range out {
		if sev, ok := set.Severity[fd.RuleID]; ok {
			// info findings are "cannot verify" notes and keep their level
			if d, found := Lookup(fd.RuleID); found && fd.Severity == d.DefaultSeverity() {
				fd.Severity = sev
			}
		}
		if f := byPath[fd.File]; f != nil {
			if fd.Anchor == "" {
				fd.Anchor = anchorAt(f, fd.Line)
			}
			if suppressed(f, fd) {
				continue
			}
		}
		res = append(res, fd)
	}
	sort.SliceStable(res, func(i, j int) bool {
		a, b := res[i], res[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		return a.RuleID < b.RuleID
	})
	return res
}

// suppressed applies `; tscnlint:disable` comments: the comment sits directly
// above a tag and covers findings located inside that tag.
func suppressed(f *model.File, fd Finding) bool {
	if len(f.Comments) == 0 {
		return false
	}
	for _, t := range f.Tags {
		if fd.Line >= t.Pos.Line && fd.Line <= t.EndLine {
			return f.Suppressed(t.Pos.Line, fd.RuleID, fd.Rule)
		}
	}
	return false
}

// Describe formats a one-line summary used by --list-rules.
func Describe(d Describer) string {
	opt := ""
	if d.OptIn() {
		opt = " (opt-in)"
	}
	return fmt.Sprintf("%-6s %-26s %-8s %s%s", d.ID(), d.Name(), d.DefaultSeverity(), d.Description(), opt)
}
