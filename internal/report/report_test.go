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
		Message: `[ext_resource] id "3_k2x8a" is also declared on line 9`,
		Anchor:  `tag:ext_resource type=string(Texture2D) path=string(res://icon.png) id=string(3_k2x8a)`},
	{RuleID: "TL202", Rule: "parent-missing", Severity: rules.Error, File: "scenes/level_01.tscn", Line: 131, Col: 1,
		Message: `node "Lamp" has parent "Props/Shelf", which is not declared before line 131`, Hint: `closest match: "Props/Shelves"`,
		Anchor: `tag:node name=string(Lamp) type=string(Node2D) parent=string(Props/Shelf)`},
	{RuleID: "TL103", Rule: "ext-unused", Severity: rules.Warning, File: "scenes/menu.tscn", Line: 4, Col: 1,
		Message: "line one\nline two: 100%",
		Anchor:  `tag:ext_resource type=string(Script) path=string(res://menu.gd) id=string(2_b)`},
	{RuleID: "TL202", Rule: "parent-missing", Severity: rules.Info, File: "scenes/menu.tscn", Line: 9, Col: 1, Message: "not verified",
		Anchor: `tag:node name=string(Lamp) parent=string(Props/Shelf)`},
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
	golden(t, "gitlab.golden", render(t, "gitlab", true))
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

// gitlabFindings renders fs with the GitLab reporter and decodes the report.
func gitlabFindings(t *testing.T, fs ...rules.Finding) []gitlabFinding {
	t.Helper()
	var b bytes.Buffer
	if err := GitLab(&b, fs); err != nil {
		t.Fatal(err)
	}
	var out []gitlabFinding
	if err := json.Unmarshal(b.Bytes(), &out); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	return out
}

// TestGitLabStructure checks the fields GitLab's Code Quality viewer reads.
func TestGitLabStructure(t *testing.T) {
	out := gitlabFindings(t, sample...)
	if len(out) != len(sample) {
		t.Fatalf("%d findings, want %d", len(out), len(sample))
	}
	wantSev := map[rules.Severity]string{rules.Error: "major", rules.Warning: "minor", rules.Info: "info"}
	printed := map[string]bool{}
	for i, g := range out {
		f := sample[i]
		switch {
		case g.Description != f.Message:
			t.Errorf("finding %d: description %q, want %q", i, g.Description, f.Message)
		case g.CheckName != f.RuleID:
			t.Errorf("finding %d: check_name %q, want %q", i, g.CheckName, f.RuleID)
		case g.Severity != wantSev[f.Severity]:
			t.Errorf("finding %d: severity %q, want %q", i, g.Severity, wantSev[f.Severity])
		case g.Fingerprint == "":
			t.Errorf("finding %d: no fingerprint", i)
		case g.Location.Path != f.File:
			t.Errorf("finding %d: path %q, want %q", i, g.Location.Path, f.File)
		case g.Location.Lines.Begin != f.Line:
			t.Errorf("finding %d: lines.begin %d, want %d", i, g.Location.Lines.Begin, f.Line)
		}
		if printed[g.Fingerprint] {
			t.Errorf("finding %d: fingerprint %s is not unique", i, g.Fingerprint)
		}
		printed[g.Fingerprint] = true
	}
	if strings.Contains(render(t, "gitlab", true), "closest match") {
		t.Errorf("hints have no place in a Code Quality report")
	}
}

// TestGitLabInfoNeedsVerbose mirrors the other reporters: info findings only
// appear with -v, and a run without findings is an empty array.
func TestGitLabInfoNeedsVerbose(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, "gitlab", sample, Summary{}, Options{}); err != nil {
		t.Fatal(err)
	}
	var out []gitlabFinding
	if err := json.Unmarshal(b.Bytes(), &out); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	if len(out) != 3 {
		t.Errorf("%d findings without -v, want 3 (info hidden):\n%s", len(out), b.String())
	}
	var clean bytes.Buffer
	if err := GitLab(&clean, nil); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(clean.String()) != "[]" {
		t.Errorf("clean run printed %q, want []", clean.String())
	}
}

func TestGitLabFingerprintIgnoresLineNumbers(t *testing.T) {
	base := rules.Finding{RuleID: "TL202", Rule: "parent-missing", Severity: rules.Error,
		File: "scenes/level_01.tscn", Line: 131, Col: 1,
		Message: `node "Lamp" has parent "Props/Shelf", which is not declared before line 131`,
		Anchor:  `tag:node name=string(Lamp) parent=string(Props/Shelf)`}
	shifted := base
	shifted.Line = 200 // lines were inserted above it, and the message quotes the new line
	shifted.Message = `node "Lamp" has parent "Props/Shelf", which is not declared before line 200`
	// Two runs of the same project, so nothing but the finding itself differs.
	if a, b := gitlabFindings(t, base)[0].Fingerprint, gitlabFindings(t, shifted)[0].Fingerprint; a != b {
		t.Errorf("fingerprint changed with the line number:\n %s\n %s", a, b)
	}
	// without an anchor the message keeps distinct findings apart
	base.Anchor, shifted.Anchor = "", ""
	if a, b := gitlabFindings(t, base)[0].Fingerprint, gitlabFindings(t, shifted)[0].Fingerprint; a == b {
		t.Errorf("findings with different messages share a fingerprint")
	}
}

func TestGitLabFingerprintsAreUnique(t *testing.T) {
	dup := rules.Finding{RuleID: "TL101", Rule: "ext-id-duplicate", Severity: rules.Error,
		File: "scenes/level_01.tscn", Line: 9, Col: 1,
		Message: `duplicate id`, Anchor: `tag:ext_resource id=string(1_a)`}
	out := gitlabFindings(t, dup, dup, dup)
	seen := map[string]bool{}
	for i, g := range out {
		if seen[g.Fingerprint] {
			t.Errorf("finding %d repeats the fingerprint of an earlier identical one", i)
		}
		seen[g.Fingerprint] = true
	}
}

// TestGitLabFingerprintIgnoresEmissionOrder covers findings that share a base:
// references inside a multi-line value all anchor to the enclosing tag alone,
// so a per-base counter tells them apart. That counter must not follow the
// order the findings came in, or an unrelated finding added to the report would
// renumber the existing ones and GitLab would show them as resolved and new.
func TestGitLabFingerprintIgnoresEmissionOrder(t *testing.T) {
	ref := rules.Finding{RuleID: "TL102", Rule: "ext-ref-undefined", Severity: rules.Error,
		File: "scenes/level_01.tscn", Line: 11, Col: 1,
		Message: `ExtResource("a") has no [ext_resource id="a"]`,
		Anchor:  `tag:node name=string(R) type=string(Node2D)`}
	second := ref
	second.Message, second.Line = `ExtResource("b") has no [ext_resource id="b"]`, 12
	late := ref // a third reference whose message sorts after both others
	late.Message, late.Line = `ExtResource("z") has no [ext_resource id="z"]`, 13
	want := map[string]string{} // description -> fingerprint of the two-finding run
	for _, g := range gitlabFindings(t, ref, second) {
		want[g.Description] = g.Fingerprint
	}
	if len(want) != 2 {
		t.Fatalf("the two findings are not distinguishable: %+v", want)
	}
	for name, fs := range map[string][]rules.Finding{
		"appended":  {ref, second, late},
		"prepended": {late, ref, second},
	} {
		got := gitlabFindings(t, fs...)
		seen := map[string]bool{}
		for _, g := range got {
			if fp, ok := want[g.Description]; ok && fp != g.Fingerprint {
				t.Errorf("%s: fingerprint of %s changed: %s -> %s", name, g.Description, fp, g.Fingerprint)
			}
			if seen[g.Fingerprint] {
				t.Errorf("%s: %s shares the fingerprint of another finding", name, g.Description)
			}
			seen[g.Fingerprint] = true
		}
	}
}

// TestGitLabPath keeps the reported path repo-relative and slash separated even
// for a Windows-style Finding.File, so GitLab can match it against the MR diff.
func TestGitLabPath(t *testing.T) {
	f := sample[0]
	f.File = `Levels\lq1.tscn`
	out := gitlabFindings(t, f)
	if got := out[0].Location.Path; got != "Levels/lq1.tscn" {
		t.Errorf("path %q, want Levels/lq1.tscn", got)
	}
}
