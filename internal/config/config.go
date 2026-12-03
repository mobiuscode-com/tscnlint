// Package config loads .tscnlint.yaml.
package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/mobiuscode-com/tscnlint/internal/rules"
)

// FileName is the default config file name inside the project root.
const FileName = ".tscnlint.yaml"

// Config mirrors the YAML document. All keys are optional.
type Config struct {
	Exclude []string          `yaml:"exclude"`
	Rules   map[string]string `yaml:"rules"`
	Strict  bool              `yaml:"strict"`
}

// Load reads a config file. A missing file is only an error when required.
func Load(path string, required bool) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && !required {
			return &Config{}, nil
		}
		return nil, err
	}
	var c Config
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && err.Error() != "EOF" {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

// ParseLevel turns off|info|warning|error into a severity; off is reported by ok=false, off=true.
func ParseLevel(s string) (sev rules.Severity, off bool, err error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "off", "false", "none":
		return 0, true, nil
	case "info":
		return rules.Info, false, nil
	case "warning", "warn":
		return rules.Warning, false, nil
	case "error":
		return rules.Error, false, nil
	}
	return 0, false, fmt.Errorf("invalid level %q (want off, info, warning or error)", s)
}

// Apply merges the config's rule levels into set.
func (c *Config) Apply(set *rules.Settings) error {
	for key, lvl := range c.Rules {
		d, ok := rules.Lookup(key)
		if !ok {
			return fmt.Errorf("config: unknown rule %q", key)
		}
		sev, off, err := ParseLevel(lvl)
		if err != nil {
			return fmt.Errorf("config: rule %s: %w", key, err)
		}
		if off {
			set.Off[d.ID()] = true
			continue
		}
		set.Severity[d.ID()] = sev
	}
	return nil
}

// ResolveRules maps a comma separated list of ids or names to rule ids.
func ResolveRules(list string) ([]string, error) {
	var ids []string
	for _, k := range strings.Split(list, ",") {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		d, ok := rules.Lookup(k)
		if !ok {
			return nil, fmt.Errorf("unknown rule %q", k)
		}
		ids = append(ids, d.ID())
	}
	return ids, nil
}
