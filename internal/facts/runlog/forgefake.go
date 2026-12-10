package runlog

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// FakeForge is a run repo's default branch, as the forge serves its run
// logs, for a test: RunLog and PutRunLog are built, and every other Forge
// call is the nil Forge's. Busy lines by others land before each of the
// next Busy writes, so each of those meets its file moved; Refuse, set, is
// every write's answer.
type FakeForge struct {
	spec.Forge
	mu    sync.Mutex
	Files map[string]string
	Busy  int
	// Flaky is how many of the next writes fail in a way that passes
	// (spec.ErrRunLogTransient); with Landed, each lands first, as a
	// write whose answer was lost does.
	Flaky   int
	Landed  bool
	Refuse  error
	Puts    int
	head    int
	version map[string]int
	at      map[string]map[string]string
}

// commitName is the fake's name for its nth commit, or a file's nth version.
func commitName(n int) string { return fmt.Sprintf("%040x", n) }

// RunLog is file at commit, or at the head where commit is "".
func (f *FakeForge) RunLog(_ context.Context, _, file, commit string) (spec.RunLogFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	files := f.Files
	if commit == "" {
		commit = commitName(f.head)
	} else if files = f.at[commit]; files == nil {
		return spec.RunLogFile{}, fmt.Errorf("no commit %s", commit)
	}
	text, ok := files[file]
	if !ok {
		return spec.RunLogFile{Commit: commit}, nil
	}
	return spec.RunLogFile{Text: text, Version: commitName(f.version[file]), Commit: commit}, nil
}

// PutRunLog writes p over its version, after any busy line by another.
func (f *FakeForge) PutRunLog(_ context.Context, p spec.RunLogPut) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Puts++
	if f.Files == nil {
		f.Files = map[string]string{}
	}
	if f.version == nil {
		f.version, f.at = map[string]int{}, map[string]map[string]string{}
	}
	if f.Refuse != nil {
		return "", f.Refuse
	}
	if f.Flaky > 0 {
		f.Flaky--
		if f.Landed {
			f.commit(p.File, p.Text)
		}
		return "", fmt.Errorf("%s: %w", p.File, spec.ErrRunLogTransient)
	}
	if f.Busy > 0 {
		f.Busy--
		f.commit(p.File, withLine(f.Files[p.File], "NOW (another): first"))
	}
	if _, ok := f.Files[p.File]; ok != (p.Over != "") || ok && p.Over != commitName(f.version[p.File]) {
		return "", fmt.Errorf("%s: %w", p.File, spec.ErrRunLogMoved)
	}
	return f.commit(p.File, p.Text), nil
}

// commit makes a commit holding text as file, and is its name.
func (f *FakeForge) commit(file, text string) string {
	f.head++
	f.Files[file] = text
	f.version[file] = f.head
	c := commitName(f.head)
	f.at[c] = maps.Clone(f.Files)
	return c
}
