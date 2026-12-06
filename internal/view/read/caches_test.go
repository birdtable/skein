package read

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/phase"
)

// noStore resumes nothing and keeps nothing.
type noStore struct{}

func (noStore) Resume(context.Context, fact.FileID) (fact.Held, bool, error) {
	return fact.Held{}, false, nil
}
func (noStore) Note(fact.FileID, string, int64, int64, []byte, fact.Facts) {}
func (noStore) Refused(fact.FileID) bool                                   { return false }

// The view's transcript cache once never let a file go and its
// git status map never pruned: a view left open for weeks grew with every
// worktree it was ever asked about. Each cache the Reader keeps is fed ten
// times its limit in distinct keys, through the reads that fill it, and
// stays at its limit; a cache the Reader keeps that caches() does not
// name, or a plain map on the Reader, fails here.
//
// What it costs when this fails: a view that runs for weeks holds memory
// for every worktree, project and run log it ever read.
func TestCachesAreBounded(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	at := time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC)
	r := New(Config{
		Now:       func() time.Time { return at },
		Git:       func(context.Context, string) (gitread.State, error) { return gitread.State{}, nil },
		Untrusted: func(context.Context, string) string { return "" },
		Phase:     func(context.Context, *formation.Formation) phase.Reading { return phase.Reading{} },
		Store:     noStore{},
		RunLogs: func(*formation.Formation, formation.Runs) (runlog.Source, error) {
			return nil, errors.New("no run log in this test")
		},
		GitTTL: time.Minute, HomeGitTTL: time.Minute,
	})
	feed := map[string]func(i int){
		"git":    func(i int) { _, _ = r.worktree(ctx, fmt.Sprintf("/work/wt-%d", i), time.Minute) },
		"trust":  func(i int) { r.untrusted(ctx, fmt.Sprintf("/work/wt-%d", i)) },
		"phases": func(i int) { _, _, _ = r.phase(ctx, &formation.Formation{Project: fmt.Sprintf("acme-%d", i)}) },
		"fedLogs": func(i int) {
			r.feedRunLogs(&formation.Formation{Runs: &formation.Runs{Repo: fmt.Sprintf("acme/hq-%d", i)}})
		},
	}
	named := map[string]bool{}
	for _, c := range r.caches() {
		named[c.name] = true
		f, ok := feed[c.name]
		if !ok {
			t.Errorf("cache %s: the test feeds it no keys; add it to feed", c.name)
			continue
		}
		if c.limit <= 0 {
			t.Errorf("cache %s: limit %d", c.name, c.limit)
			continue
		}
		for i := range 10 * c.limit {
			f(i)
		}
		if n := c.len(); n > c.limit {
			t.Errorf("cache %s holds %d after %d distinct keys, past its limit of %d", c.name, n, 10*c.limit, c.limit)
		}
	}
	// whole is a map field that is one reading, replaced whole, never keyed
	whole := map[string]string{"procs": "one sample of the process table, replaced at each read"}
	for f := range reflect.TypeFor[Reader]().Fields() {
		switch {
		case f.Type.Kind() == reflect.Map && whole[f.Name] == "":
			t.Errorf("Reader.%s is a map with no limit: make it a capped and name it in caches()", f.Name)
		case strings.HasPrefix(f.Type.Name(), "capped[") && !named[f.Name]:
			t.Errorf("Reader.%s is a cache that caches() does not name", f.Name)
		}
	}
}
