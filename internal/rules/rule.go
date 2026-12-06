// Package rules holds the lint rules, their registry and the runner.
package rules

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/model"
)

// Severity of a finding.
type Severity int

const (
	Info Severity = iota
	Warning
	Error
)

func (s Severity) String() string {
	switch s {
	case Info:
		return "info"
	case Warning:
		return "warning"
	}
	return "error"
}

func (s Severity) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

// Finding is one reported problem.
type Finding struct {
	RuleID   string   `json:"rule_id"`
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	File     string   `json:"file"` // relative to project root
	Line     int      `json:"line"`
	Col      int      `json:"col"`
	Message  string   `json:"message"`
	Hint     string   `json:"hint,omitempty"`
	// Anchor is the source content the finding sits in (enclosing tag plus
	// property), computed by Run. It carries no line numbers, which lets the
	// gitlab reporter build fingerprints that survive edits above the finding.
	// It is internal: no format prints it and --format json omits it.
	Anchor string `json:"-"`
}

// Project is the view of the project the rules need. It may be nil in
// Context, in which case project-dependent checks are skipped.
type Project interface {
	Root() string
	// Exists reports whether the project-relative file exists on disk.
	Exists(rel string) bool
	// UIDOfFile returns the uid of the file (header, .uid or .import), or "".
	UIDOfFile(rel string) string
	// FilesWithUID returns all project files that claim the uid.
	FilesWithUID(uid string) []string
	// Scene returns the parsed .tscn/.tres at rel (memoized), or nil.
	Scene(rel string) *model.File
	ReadFile(rel string) ([]byte, error)
}

// Context is passed to every rule.
type Context struct {
	Proj Project
	// WholeProject is true when every project file is being linted, so
	// project-wide findings may be reported on files that are not targets.
	WholeProject bool
	// DuplicateUIDs lists uid -> claiming files for uids claimed more than once.
	DuplicateUIDs map[string][]string
}

// Rule checks a single file.
type Rule interface {
	ID() string
	Name() string
	Description() string
	DefaultSeverity() Severity
	OptIn() bool
	Check(ctx *Context, f *model.File, emit func(Finding))
}

// ProjectRule checks all files together.
type ProjectRule interface {
	ID() string
	Name() string
	Description() string
	DefaultSeverity() Severity
	OptIn() bool
	CheckProject(ctx *Context, files []*model.File, emit func(Finding))
}

// Meta implements the descriptive half of Rule.
type Meta struct {
	id, name, desc string
	sev            Severity
	optIn          bool
}

func (m Meta) ID() string                { return m.id }
func (m Meta) Name() string              { return m.name }
func (m Meta) Description() string       { return m.desc }
func (m Meta) DefaultSeverity() Severity { return m.sev }
func (m Meta) OptIn() bool               { return m.optIn }

// Describer is the common subset of Rule and ProjectRule.
type Describer interface {
	ID() string
	Name() string
	Description() string
	DefaultSeverity() Severity
	OptIn() bool
}

var registry []Describer

func register(r Describer) { registry = append(registry, r) }

// All returns all rules sorted by id.
func All() []Describer {
	out := append([]Describer(nil), registry...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// Lookup finds a rule by id (case-insensitive) or name.
func Lookup(key string) (Describer, bool) {
	for _, r := range registry {
		if strings.EqualFold(r.ID(), key) || r.Name() == key {
			return r, true
		}
	}
	return nil, false
}

// at builds a finding for rule m at a position in f.
func (m Meta) at(f *model.File, p model.Pos, msg string, hint ...string) Finding {
	fd := Finding{RuleID: m.id, Rule: m.name, Severity: m.sev, File: f.Path, Line: p.Line, Col: p.Col, Message: msg}
	if len(hint) > 0 {
		fd.Hint = hint[0]
	}
	return fd
}

func (m Meta) atSev(f *model.File, sev Severity, p model.Pos, msg string, hint ...string) Finding {
	fd := m.at(f, p, msg, hint...)
	fd.Severity = sev
	return fd
}

func q(s string) string { return fmt.Sprintf("%q", s) }
