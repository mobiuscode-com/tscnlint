package project

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/mobiuscode-com/tscnlint/internal/lexer"
	"github.com/mobiuscode-com/tscnlint/internal/model"
)

// Index knows every file of the project and the uid each one claims. It
// implements rules.Project.
type Index struct {
	root   string
	files  map[string]bool     // project-relative path -> exists
	uidOf  map[string]string   // file -> uid
	byUID  map[string][]string // uid -> files (sorted)
	mu     sync.Mutex
	scenes map[string]*model.File
	staged map[string][]byte // optional overrides (index versions)
}

// Build indexes the project below root. The uid sources are the header of
// .tscn/.tres files, the sibling <file>.uid (Godot 4.4+) and the [remap]
// section of <file>.import; only those few bytes are read.
func Build(root string) (*Index, error) {
	rels, err := Walk(root, root, nil, func(string) bool { return true })
	if err != nil {
		return nil, err
	}
	ix := &Index{root: root, files: make(map[string]bool, len(rels)), uidOf: map[string]string{}, byUID: map[string][]string{}, scenes: map[string]*model.File{}}
	for _, r := range rels {
		ix.files[r] = true
	}
	type result struct{ file, uid string }
	jobs := make(chan string)
	results := make(chan result)
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for rel := range jobs {
				file, uid := readUID(root, rel)
				if uid != "" {
					results <- result{file, uid}
				}
			}
		}()
	}
	go func() {
		for _, r := range rels {
			if IsLintable(r) || strings.HasSuffix(r, ".uid") || strings.HasSuffix(r, ".import") {
				jobs <- r
			}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	for r := range results {
		ix.uidOf[r.file] = r.uid
		ix.byUID[r.uid] = append(ix.byUID[r.uid], r.file)
	}
	for _, fs := range ix.byUID {
		sort.Strings(fs)
	}
	return ix, nil
}

// readUID returns the file a uid belongs to and the uid, reading as little as possible.
func readUID(root, rel string) (file, uid string) {
	fh, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "", ""
	}
	defer fh.Close()
	switch {
	case strings.HasSuffix(rel, ".uid"):
		b, _ := io.ReadAll(io.LimitReader(fh, 256))
		return strings.TrimSuffix(rel, ".uid"), strings.TrimSpace(string(b))
	case strings.HasSuffix(rel, ".import"):
		sc := bufio.NewScanner(fh)
		inRemap := false
		for sc.Scan() {
			l := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(l, "[") {
				inRemap = l == "[remap]"
				continue
			}
			if inRemap {
				if v, ok := strings.CutPrefix(l, "uid="); ok {
					return strings.TrimSuffix(rel, ".import"), strings.Trim(v, `"`)
				}
			}
		}
		return "", ""
	default:
		return rel, HeaderUID(fh)
	}
}

// HeaderUID reads the uid attribute from the first line of a scene/resource.
func HeaderUID(r io.Reader) string {
	br := bufio.NewReaderSize(r, 1024)
	line, _ := br.ReadBytes('\n')
	toks := lexer.Lex(line)
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].Kind == lexer.Ident && toks[i].Text == "uid" && toks[i+1].Kind == lexer.Eq && toks[i+2].Kind == lexer.String {
			return toks[i+2].Text
		}
	}
	return ""
}

// Root implements rules.Project.
func (ix *Index) Root() string { return ix.root }

// Exists implements rules.Project.
func (ix *Index) Exists(rel string) bool { return ix.files[rel] }

// UIDOfFile implements rules.Project.
func (ix *Index) UIDOfFile(rel string) string { return ix.uidOf[rel] }

// FilesWithUID implements rules.Project.
func (ix *Index) FilesWithUID(uid string) []string { return ix.byUID[uid] }

// DuplicateUIDs returns uid -> files for every uid claimed more than once.
func (ix *Index) DuplicateUIDs() map[string][]string {
	out := map[string][]string{}
	for u, fs := range ix.byUID {
		if len(fs) > 1 {
			out[u] = fs
		}
	}
	return out
}

// Add registers an already parsed file so Scene does not parse it again.
func (ix *Index) Add(f *model.File) {
	ix.mu.Lock()
	ix.scenes[f.Path] = f
	ix.mu.Unlock()
}

// Scene implements rules.Project: it parses on first use and memoizes.
func (ix *Index) Scene(rel string) *model.File {
	ix.mu.Lock()
	f, ok := ix.scenes[rel]
	ix.mu.Unlock()
	if ok {
		return f
	}
	src, err := ix.ReadFile(rel)
	if err == nil && IsLintable(rel) {
		f = model.Parse(rel, src)
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if prev, ok := ix.scenes[rel]; ok {
		return prev
	}
	ix.scenes[rel] = f
	return f
}

// ReadFile implements rules.Project.
func (ix *Index) ReadFile(rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(ix.root, filepath.FromSlash(rel)))
}
