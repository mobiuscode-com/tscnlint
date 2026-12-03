package report

import (
	"encoding/json"
	"fmt"
	"io"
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

func sarifLevel(s rules.Severity) string {
	switch s {
	case rules.Error:
		return "error"
	case rules.Warning:
		return "warning"
	}
	return "note"
}
