// Package report renders findings in human and machine formats.
package report

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

// Summary of a run.
type Summary struct {
	Errors            int           `json:"errors"`
	Warnings          int           `json:"warnings"`
	Infos             int           `json:"infos"`
	FilesWithFindings int           `json:"files_with_findings"`
	FilesChecked      int           `json:"files_checked"`
	Duration          time.Duration `json:"-"`
	DurationMS        int64         `json:"duration_ms"`
}

// Summarize counts findings.
func Summarize(fs []rules.Finding, filesChecked int, d time.Duration) Summary {
	s := Summary{FilesChecked: filesChecked, Duration: d, DurationMS: d.Milliseconds()}
	files := map[string]bool{}
	for _, f := range fs {
		switch f.Severity {
		case rules.Error:
			s.Errors++
		case rules.Warning:
			s.Warnings++
		default:
			s.Infos++
			continue
		}
		files[f.File] = true
	}
	s.FilesWithFindings = len(files)
	return s
}

// Options for the renderers.
type Options struct {
	Color   bool
	Verbose bool   // include info findings and timing
	Version string // tool version, used by sarif
}

// Text writes the default human-readable report.
func Text(w io.Writer, fs []rules.Finding, sum Summary, o Options) {
	col := func(code, s string) string {
		if !o.Color {
			return s
		}
		return "\x1b[" + code + "m" + s + "\x1b[0m"
	}
	last := ""
	for _, f := range fs {
		if f.Severity == rules.Info && !o.Verbose {
			continue
		}
		if f.File != last {
			if last != "" {
				fmt.Fprintln(w)
			}
			fmt.Fprintln(w, col("1;4", f.File))
			last = f.File
		}
		sev := fmt.Sprintf("%-8s", f.Severity)
		switch f.Severity {
		case rules.Error:
			sev = col("31", sev)
		case rules.Warning:
			sev = col("33", sev)
		default:
			sev = col("36", sev)
		}
		fmt.Fprintf(w, "  %-7s %s %s %-26s %s\n", fmt.Sprintf("%d:%d", f.Line, f.Col), sev, f.RuleID, f.Rule, f.Message)
		if f.Hint != "" {
			fmt.Fprintf(w, "  %s hint: %s\n", strings.Repeat(" ", 7+1+8+1+5+1+26), col("2", f.Hint))
		}
	}
	if last != "" {
		fmt.Fprintln(w)
	}
	line := fmt.Sprintf("%s, %s in %d of %d files",
		plural(sum.Errors, "error"), plural(sum.Warnings, "warning"), sum.FilesWithFindings, sum.FilesChecked)
	if o.Verbose {
		line += fmt.Sprintf(" (%d ms)", sum.Duration.Milliseconds())
		if sum.Infos > 0 {
			line += fmt.Sprintf(", %s", plural(sum.Infos, "info"))
		}
	}
	fmt.Fprintln(w, line)
}

func plural(n int, w string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", w)
	}
	return fmt.Sprintf("%d %ss", n, w)
}
