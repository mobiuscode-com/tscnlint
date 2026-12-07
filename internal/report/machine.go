package report

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

// JSON writes {"version":1,"findings":[...],"summary":{...}}.
func JSON(w io.Writer, fs []rules.Finding, sum Summary) error {
	if fs == nil {
		fs = []rules.Finding{}
	}
	doc := struct {
		Version  int             `json:"version"`
		Findings []rules.Finding `json:"findings"`
		Summary  Summary         `json:"summary"`
	}{1, fs, sum}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

var (
	dataEscaper = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	propEscaper = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
)

// GitHub writes workflow commands that GitHub shows as annotations.
func GitHub(w io.Writer, fs []rules.Finding) {
	for _, f := range fs {
		kind := "error"
		switch f.Severity {
		case rules.Warning:
			kind = "warning"
		case rules.Info:
			kind = "notice"
		}
		msg := f.Message
		if f.Hint != "" {
			msg += " (hint: " + f.Hint + ")"
		}
		fmt.Fprintf(w, "::%s file=%s,line=%d,col=%d,title=%s::%s\n", kind,
			propEscaper.Replace(f.File), f.Line, f.Col, propEscaper.Replace(f.RuleID+" "+f.Rule), dataEscaper.Replace(msg))
	}
}

// SARIF writes a SARIF 2.1.0 log with one rule entry per rule id.
func SARIF(w io.Writer, fs []rules.Finding, version string) error {
	type text struct {
		Text string `json:"text"`
	}
	type rule struct {
		ID                   string            `json:"id"`
		Name                 string            `json:"name"`
		ShortDescription     text              `json:"shortDescription"`
		DefaultConfiguration map[string]string `json:"defaultConfiguration"`
	}
	type region struct {
		StartLine   int `json:"startLine"`
		StartColumn int `json:"startColumn"`
	}
	type location struct {
		PhysicalLocation struct {
			ArtifactLocation struct {
				URI       string `json:"uri"`
				URIBaseID string `json:"uriBaseId"`
			} `json:"artifactLocation"`
			Region region `json:"region"`
		} `json:"physicalLocation"`
	}
	type result struct {
		RuleID    string     `json:"ruleId"`
		RuleIndex int        `json:"ruleIndex"`
		Level     string     `json:"level"`
		Message   text       `json:"message"`
		Locations []location `json:"locations"`
	}
	var rs []rule
	index := map[string]int{}
	for i, d := range rules.All() {
		index[d.ID()] = i
		rs = append(rs, rule{d.ID(), d.Name(), text{d.Description()}, map[string]string{"level": sarifLevel(d.DefaultSeverity())}})
	}
	results := []result{}
	for _, f := range fs {
		msg := f.Message
		if f.Hint != "" {
			msg += " Hint: " + f.Hint
		}
		var loc location
		loc.PhysicalLocation.ArtifactLocation.URI = f.File
		loc.PhysicalLocation.ArtifactLocation.URIBaseID = "%SRCROOT%"
		loc.PhysicalLocation.Region = region{f.Line, f.Col}
		results = append(results, result{f.RuleID, index[f.RuleID], sarifLevel(f.Severity), text{msg}, []location{loc}})
	}
	if version == "" {
		version = "dev"
	}
	doc := map[string]any{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs": []any{map[string]any{
			"tool": map[string]any{"driver": map[string]any{
				"name":           "tscnlint",
				"version":        version,
				"informationUri": "https://github.com/mobiuscode-com/tscnlint",
				"rules":          rs,
			}},
			"results": results,
		}},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// gitlabFinding is one entry of a GitLab Code Quality report, the Code Climate
// subset GitLab shows in the MR widget via `artifacts:reports:codequality`
// (see "Implement a custom tool" in the GitLab docs).
type gitlabFinding struct {
	Description string         `json:"description"`
	CheckName   string         `json:"check_name"`
	Severity    string         `json:"severity"`
	Fingerprint string         `json:"fingerprint"`
	Location    gitlabLocation `json:"location"`
}

type gitlabLocation struct {
	Path  string      `json:"path"`
	Lines gitlabLines `json:"lines"`
}

type gitlabLines struct {
	Begin int `json:"begin"`
}

// GitLab writes the Code Quality array described by gitlabFinding. Findings
// keep the order rules.Run produced and a clean run writes []. GitLab has no
// hint field, so Finding.Hint is left out; -v still controls whether info
// findings appear at all, as in every other format.
func GitLab(w io.Writer, fs []rules.Finding) error {
	fps := gitlabFingerprints(fs)
	out := []gitlabFinding{}
	for i, f := range fs {
		out = append(out, gitlabFinding{
			Description: f.Message,
			CheckName:   f.RuleID,
			Severity:    gitlabSeverity(f.Severity),
			Fingerprint: fps[i],
			Location:    gitlabLocation{Path: gitlabPath(f.File), Lines: gitlabLines{f.Line}},
		})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func gitlabSeverity(s rules.Severity) string {
	switch s {
	case rules.Error:
		return "major"
	case rules.Warning:
		return "minor"
	}
	return "info"
}

// gitlabPath keeps a path relative to the project root tscnlint linted (the
// directory holding project.godot, or --root) and slash separated, so neither
// an absolute path nor a Windows path can leak into the report GitLab matches
// against the MR diff. When the project sits in a subdirectory of the
// repository, GitLab only finds the diff if the job runs from the repo root.
func gitlabPath(p string) string {
	return filepath.ToSlash(strings.ReplaceAll(p, "\\", "/"))
}

// gitlabBase is what identifies a finding across runs: rule, file, the source
// it sits in and its column. The line number is deliberately absent (as is any
// message quoting one), so a finding keeps its fingerprint when lines are
// inserted above it.
func gitlabBase(f rules.Finding) string {
	base := strings.Join([]string{f.RuleID, gitlabPath(f.File), f.Anchor, strconv.Itoa(f.Col)}, "\x00")
	if f.Anchor == "" {
		// No enclosing tag (e.g. a finding on a conflict marker): fall back to
		// the message so distinct problems stay distinct.
		base += "\x00" + f.Message
	}
	return base
}

// gitlabFingerprints hashes gitlabBase for every finding, in the order of fs.
// Findings that share a base - two distinct problems in the same tag and
// column - are numbered, which is what keeps their fingerprints apart. The
// number is assigned in message then line order within the group rather than in
// emission order, so an edit elsewhere in the file cannot renumber findings it
// does not touch; only adding a genuinely new finding whose message sorts first
// shifts the numbering of its duplicates. Changing these inputs renumbers every
// fingerprint, so they are part of the report contract.
func gitlabFingerprints(fs []rules.Finding) []string {
	groups := map[string][]int{}
	for i, f := range fs {
		b := gitlabBase(f)
		groups[b] = append(groups[b], i)
	}
	out := make([]string, len(fs))
	for base, idx := range groups {
		sort.SliceStable(idx, func(a, b int) bool {
			x, y := fs[idx[a]], fs[idx[b]]
			if x.Message != y.Message {
				return x.Message < y.Message
			}
			return x.Line < y.Line
		})
		for n, i := range idx {
			sum := sha256.Sum256([]byte(base + "\x00" + strconv.Itoa(n)))
			out[i] = hex.EncodeToString(sum[:])
		}
	}
	return out
}

func sarifLevel(s rules.Severity) string {
	switch s {
	case rules.Error:
		return "error"
	case rules.Warning:
		return "warning"
	}
	return "note"
}
