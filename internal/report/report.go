package report

import (
	"fmt"
	"io"
	"sort"

	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

var formats = map[string]bool{"text": true, "json": true, "github": true, "sarif": true, "gitlab": true}

// ValidFormat reports whether name is a known reporter.
func ValidFormat(name string) bool { return formats[name] }

// Formats lists the reporter names.
func Formats() []string {
	var out []string
	for k := range formats {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Write renders findings in the named format. Info findings are only shown
// when o.Verbose is set, in every format.
func Write(w io.Writer, format string, fs []rules.Finding, sum Summary, o Options) error {
	if !o.Verbose {
		kept := make([]rules.Finding, 0, len(fs))
		for _, f := range fs {
			if f.Severity != rules.Info {
				kept = append(kept, f)
			}
		}
		fs = kept
	}
	switch format {
	case "text":
		Text(w, fs, sum, o)
		return nil
	case "json":
		return JSON(w, fs, sum)
	case "github":
		GitHub(w, fs)
		return nil
	case "sarif":
		return SARIF(w, fs, o.Version)
	case "gitlab":
		return GitLab(w, fs)
	}
	return fmt.Errorf("unknown format %q", format)
}
