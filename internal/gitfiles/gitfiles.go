// Package gitfiles discovers changed files through the git executable.
package gitfiles

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

func lines(b []byte) []string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Changed returns files below dir (relative to dir) that differ from ref in
// the working tree or index, plus untracked files. Deleted files are omitted.
func Changed(dir, ref string) ([]string, error) {
	diff, err := git(dir, "diff", "--name-only", "--relative", "--diff-filter=ACMRT", "-z", ref, "--")
	if err != nil {
		return nil, err
	}
	untracked, err := git(dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, b := range [][]byte{diff, untracked} {
		for _, p := range strings.Split(string(b), "\x00") {
			if p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// Staged returns files below dir (relative to dir) that are added or modified in the index.
func Staged(dir string) ([]string, error) {
	b, err := git(dir, "diff", "--cached", "--name-only", "--relative", "--diff-filter=ACMRT", "-z", "--")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range strings.Split(string(b), "\x00") {
		if p != "" {
			out = append(out, p)
		}
	}
	return out, nil
}

// StagedContent returns the index version of a file (git show :path).
func StagedContent(dir, rel string) ([]byte, error) {
	return git(dir, "show", ":./"+rel)
}

// HooksDir returns the directory git runs hooks from (honors core.hooksPath).
func HooksDir(dir string) (string, error) {
	b, err := git(dir, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}
