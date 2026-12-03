package report

import (
	"fmt"
	"io"

	"github.com/mobiuscode/tscnlint/internal/rules"
)

var formats = map[string]bool{"text": true}

// ValidFormat reports whether name is a known reporter.
func ValidFormat(name string) bool { return formats[name] }

// Write renders findings in the named format.
func Write(w io.Writer, format string, fs []rules.Finding, sum Summary, o Options) error {
	switch format {
	case "text":
		Text(w, fs, sum, o)
		return nil
	}
	return fmt.Errorf("unknown format %q", format)
}
