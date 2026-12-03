// Package project discovers the Godot project root, walks its files and
// indexes uids.
package project

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// FindRoot walks up from start to the nearest directory holding project.godot.
func FindRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if st, err := os.Stat(filepath.Join(dir, "project.godot")); err == nil && !st.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no project.godot found in " + start + " or any parent directory")
		}
		dir = parent
	}
}

// IsLintable reports whether name is a scene or text resource.
func IsLintable(name string) bool {
	return strings.HasSuffix(name, ".tscn") || strings.HasSuffix(name, ".tres")
}

// Walk returns the project-relative (slash separated) paths of all files under
// dir inside root for which keep returns true. Directories named .git or
// .godot, directories containing a .gdignore file and paths matching an
// exclude pattern are skipped.
func Walk(root, dir string, excludes []string, keep func(rel string) bool) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "." {
				return nil
			}
			name := d.Name()
			if name == ".git" || name == ".godot" || Excluded(rel, excludes) {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, ".gdignore")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if keep(rel) && !Excluded(rel, excludes) {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// Excluded reports whether rel matches one of the glob patterns. A pattern
// supports * (within a segment), ? and ** (any number of segments).
func Excluded(rel string, patterns []string) bool {
	for _, p := range patterns {
		if GlobMatch(p, rel) {
			return true
		}
	}
	return false
}

// GlobMatch matches a slash separated path against a pattern with ** support.
// A pattern that ends in "/**" also matches the directory itself.
func GlobMatch(pattern, p string) bool {
	pattern = strings.TrimPrefix(pattern, "./")
	if strings.HasSuffix(pattern, "/**") && p == strings.TrimSuffix(pattern, "/**") {
		return true
	}
	return matchSegs(strings.Split(pattern, "/"), strings.Split(p, "/"))
}

func matchSegs(pat, segs []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			if len(pat) == 1 {
				return true
			}
			for i := 0; i <= len(segs); i++ {
				if matchSegs(pat[1:], segs[i:]) {
					return true
				}
			}
			return false
		}
		if len(segs) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], segs[0]); !ok {
			return false
		}
		pat, segs = pat[1:], segs[1:]
	}
	return len(segs) == 0
}
