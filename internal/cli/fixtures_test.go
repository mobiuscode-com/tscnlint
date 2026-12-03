package cli

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/mobiuscode-com/tscnlint/internal/report"
	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

var update = flag.Bool("update", false, "rewrite golden files")

var wantRe = regexp.MustCompile(`;\s*want(\+1)?:\s*([A-Z0-9, ]+)`)

// allRules enables every rule including opt-in ones.
func allRules() *rules.Settings {
	s := rules.NewSettings()
	for _, d := range rules.All() {
		s.Enabled[d.ID()] = true
	}
	return s
}

// wants scans `; want: TLxxx[,TLyyy]` markers in every lintable file of dir.
func wants(t *testing.T, dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".tscn") || strings.HasSuffix(p, ".tres")) {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		fh, _ := os.Open(p)
		defer fh.Close()
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for n := 1; sc.Scan(); n++ {
			if m := wantRe.FindStringSubmatch(sc.Text()); m != nil {
				line := n
				if m[1] != "" {
					line++ // `; want+1:` marks the following line
				}
				for _, id := range strings.FieldsFunc(m[2], func(r rune) bool { return r == ',' || r == ' ' }) {
					out = append(out, fmt.Sprintf("%s:%d %s", filepath.ToSlash(rel), line, id))
				}
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestRuleFixtures(t *testing.T) {
	dirs, _ := filepath.Glob("../../testdata/rules/*")
	if len(dirs) == 0 {
		t.Fatal("no fixtures")
	}
	for _, dir := range dirs {
		dir := dir
		t.Run(filepath.Base(dir), func(t *testing.T) {
			fs, _, err := LintDir(dir, allRules())
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range fs {
				if f.Severity == rules.Info {
					continue
				}
				got = append(got, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.RuleID))
			}
			sort.Strings(got)
			want := wants(t, dir)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("findings differ\n got:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
			}
			// golden text output
			var buf bytes.Buffer
			report.Text(&buf, fs, report.Summarize(fs, 0, 0), report.Options{})
			golden := filepath.Join(dir, "expected.txt")
			if *update {
				os.WriteFile(golden, buf.Bytes(), 0o644)
			} else if b, err := os.ReadFile(golden); err != nil || strings.ReplaceAll(string(b), "\r\n", "\n") != buf.String() {
				t.Errorf("expected.txt differs (run go test ./internal/cli -update)\n--- got\n%s--- want\n%s", buf.String(), b)
			}
			// the fixture must exercise the rule it is named after
			id := strings.SplitN(filepath.Base(dir), "_", 2)[0]
			found := false
			for _, w := range want {
				found = found || strings.HasSuffix(w, " "+id)
			}
			if !found {
				t.Errorf("fixture has no want marker for %s", id)
			}
		})
	}
}

func TestCleanProject(t *testing.T) {
	fs, files, err := LintDir("../../testdata/clean", allRules())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no files linted")
	}
	for _, f := range fs {
		if f.Severity != rules.Info {
			t.Errorf("unexpected finding %+v", f)
		}
	}
}
