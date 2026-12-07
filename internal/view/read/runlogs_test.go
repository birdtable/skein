package read_test

import (
	"context"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// nowStore keeps the NOW lines noted, and resumes nothing.
type nowStore struct {
	mu   sync.Mutex
	nows []fact.RunNow
}

func (s *nowStore) Resume(context.Context, fact.FileID) (fact.Held, bool, error) {
	return fact.Held{}, false, nil
}
func (s *nowStore) Note(_ fact.FileID, _ string, _, _ int64, _ []byte, f fact.Facts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nows = append(s.nows, f.RunNows...)
}
func (*nowStore) Refused(fact.FileID) bool { return false }

// #276: the view hands each project's run logs to the index behind its
// answers, at most once a minute a place, so the index has the NOW lines
// without an answer waiting on a fetch.
//
// What it costs when this fails: the index never has a NOW line, or each
// answer fetches and blames every run log.
func TestTheViewFeedsTheRunLogsToTheIndexOnceAMinute(t *testing.T) {
	s := &nowStore{}
	cfg := readtest.Config(t)
	cfg.Store = s
	projects := cfg.Projects
	cfg.Projects = func() ([]registry.Project, error) {
		ps, err := projects()
		for _, p := range ps {
			if p.Formation != nil {
				p.Formation.Runs = &formation.Runs{Repo: "acme/hq"}
			}
		}
		return ps, err
	}
	var mu sync.Mutex
	opened := 0
	cfg.RunLogs = func(f *formation.Formation, at formation.RunLog) (spec.RunLogFeed, error) {
		mu.Lock()
		defer mu.Unlock()
		opened++
		return runlog.FeedOf(f, at.Repo, runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-21.md": "NOW (hub): hq#12\n"}, At: readtest.Now}), nil
	}
	r := read.New(cfg)
	for range 2 {
		if _, err := r.Home(bg); err != nil {
			t.Fatal(err)
		}
	}
	r.Close()
	if opened != 1 || len(s.nows) != 1 || s.nows[0].Agent != "hub" || s.nows[0].Ticket != "acme/hq#12" {
		t.Errorf("opened the logs %d times; noted %+v", opened, s.nows)
	}
}
