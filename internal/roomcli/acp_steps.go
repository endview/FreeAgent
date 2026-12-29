package roomcli

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Some agy versions publish status-only ACP updates. The isolated CLI writes
// search output under the exact session ID issued by session/new. Never
// enumerate sessions or read transcripts, raw inputs, or model reasoning.
type searchSteps struct {
	home, dir string
	missing   int
	seen      map[string]bool
}

var agySessionID = regexp.MustCompile("^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$")

func newSearchSteps(home, id string) *searchSteps {
	if home == "" || !agySessionID.MatchString(id) {
		return nil
	}
	dir := filepath.Join(".gemini", "antigravity-cli", "brain", id, ".system_generated", "steps")
	if _, e := os.Lstat(filepath.Join(home, dir)); !errors.Is(e, fs.ErrNotExist) {
		return nil
	}
	return &searchSteps{home: home, dir: dir, seen: map[string]bool{}}
}

func (w *wire) readSteps() {
	s := w.steps
	if s == nil || s.missing == 0 {
		return
	}
	r := w.options.Search
	root, e := os.OpenRoot(s.home)
	if e != nil {
		return
	}
	defer root.Close()
	dir, e := root.OpenRoot(s.dir)
	if e != nil {
		return
	}
	defer dir.Close()
	entries, e := fs.ReadDir(dir.FS(), ".")
	if e != nil {
		return
	}
	for _, entry := range entries {
		if s.missing == 0 || len(r.Progress.Excerpts) >= 32 {
			return
		}
		n := entry.Name()
		if !entry.IsDir() || s.seen[n] {
			continue
		}
		if _, e := strconv.ParseUint(n, 10, 32); e != nil {
			continue
		}
		file := filepath.Join(n, "output.txt")
		st, e := dir.Lstat(file)
		if e != nil || !st.Mode().IsRegular() || st.Size() > 256<<10 {
			continue
		}
		f, e := dir.Open(file)
		if e != nil {
			continue
		}
		b, e := io.ReadAll(io.LimitReader(f, 256<<10))
		f.Close()
		if e != nil || !utf8.Valid(b) {
			continue
		}
		header, result, ok := strings.Cut(string(b), "returned the following summary:")
		if !ok || !strings.HasPrefix(header, "The search for ") || strings.TrimSpace(result) == "" {
			continue
		}
		s.seen[n] = true
		s.missing--
		r.Progress.Excerpts = append(r.Progress.Excerpts, searchExcerpt(strings.ReplaceAll(result, "\x00", "")))
	}
}

func (w *wire) collectSteps() {
	if w.steps == nil || w.steps.missing == 0 {
		return
	}
	before := w.steps.missing
	w.readSteps()
	if before != w.steps.missing && w.options.Search.Checkpoint != nil {
		_ = w.options.Search.Checkpoint(w.options.Search.Progress)
	}
}
