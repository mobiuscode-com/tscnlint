package report

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

var update = flag.Bool("update", false, "rewrite golden files")

var sample = []rules.Finding{
	{RuleID: "TL101", Rule: "ext-id-duplicate", Severity: rules.Error, File: "scenes/level_01.tscn", Line: 14, Col: 1,
		Message: `[ext_resource] id "3_k2x8a" is also declared on line 9`},
	{RuleID: "TL202", Rule: "parent-missing", Severity: rules.Error, File: "scenes/level_01.tscn", Line: 131, Col: 1,
		Message: `node "Lamp" has parent "Props/Shelf", which is not declared before line 131`, Hint: `closest match: "Props/Shelves"`},
	{RuleID: "TL103", Rule: "ext-unused", Severity: rules.Warning, File: "scenes/menu.tscn", Line: 4, Col: 1,
		Message: "line one\nline two: 100%"},
	{RuleID: "TL202", Rule: "parent-missing", Severity: rules.Info, File: "scenes/menu.tscn", Line: 9, Col: 1, Message: "not verified"},
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(p, []byte(got), 0o644)
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != got {
		t.Errorf("%s differs (run go test ./internal/report -update)\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

func render(t *testing.T, format string, verbose bool) string {
	var b bytes.Buffer
	sum := Summarize(sample, 214, 38*time.Millisecond)
	sum.DurationMS = 0 // keep goldens stable
	if err := Write(&b, format, sample, sum, Options{Verbose: verbose, Version: "test"}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestGolden(t *testing.T) {
	golden(t, "text.golden", render(t, "text", false))
	golden(t, "text_verbose.golden", render(t, "text", true))
	golden(t, "json.golden", render(t, "json", false))
	golden(t, "github.golden", render(t, "github", false))
	golden(t, "sarif.golden", render(t, "sarif", false))
}

func TestGitHubEscaping(t *testing.T) {
	out := render(t, "github", false)
	if strings.Count(out, "\n") != 3 {
		t.Errorf("multi-line message must stay on one line:\n%s", out)
	}
	if !strings.Contains(out, "line one%0Aline two: 100%25") {
		t.Errorf("message not escaped:\n%s", out)
	}
}

func TestJSONEmptyFindingsIsArray(t *testing.T) {
	var b bytes.Buffer
	JSON(&b, nil, Summary{})
	if !strings.Contains(b.String(), `"findings": []`) {
		t.Errorf("findings should be [] not null:\n%s", b.String())
	}
}

// TestSARIFStructure checks the parts of SARIF 2.1.0 that GitHub and GitLab
// code scanning require. (The full JSON schema is not vendored: the project
// depends on the standard library and yaml.v3 only.)
func TestSARIFStructure(t *testing.T) {
	var doc struct {
		Schema  string `json:"$schema"`
		Version string `json:"version"`
		Runs    []struct {
			Tool struct {
				Driver struct {
					Name  string `json:"name"`
					Rules []struct {
						ID               string `json:"id"`
						ShortDescription struct {
							Text string `json:"text"`
						} `json:"shortDescription"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID    string                `json:"ruleId"`
				RuleIndex int                   `json:"ruleIndex"`
				Level     string                `json:"level"`
				Message   struct{ Text string } `json:"message"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct{ URI string }    `json:"artifactLocation"`
						Region           struct{ StartLine int } `json:"region"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(render(t, "sarif", true)), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != "2.1.0" || len(doc.Runs) != 1 || doc.Runs[0].Tool.Driver.Name == "" {
		t.Fatalf("bad envelope: %+v", doc)
	}
	run := doc.Runs[0]
	if len(run.Tool.Driver.Rules) != len(rules.All()) {
		t.Errorf("want one rule entry per rule id: %d vs %d", len(run.Tool.Driver.Rules), len(rules.All()))
	}
	levels := map[string]bool{"error": true, "warning": true, "note": true, "none": true}
	for _, r := range run.Results {
		if run.Tool.Driver.Rules[r.RuleIndex].ID != r.RuleID {
			t.Errorf("ruleIndex %d does not point at %s", r.RuleIndex, r.RuleID)
		}
		if !levels[r.Level] || r.Message.Text == "" || len(r.Locations) != 1 ||
			r.Locations[0].PhysicalLocation.ArtifactLocation.URI == "" || r.Locations[0].PhysicalLocation.Region.StartLine < 1 {
			t.Errorf("incomplete result: %+v", r)
		}
	}
}
