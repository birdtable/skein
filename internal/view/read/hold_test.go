package read_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// A start skein-engine holds is marked as one the ledger holds is: an
// account's limit as a limit, and since the hold began. Held starts that were
// not read are said unread, and make no agent queued.
//
// What it costs when this fails: the app says nothing of why a start waits,
// or since when, or an Engine that did not answer reads as an empty queue.
func TestAStartTheEngineHoldsSaysItsLimitAndSince(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the environment (t.Setenv)
	cfg := readtest.Config(t)
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	at := readtest.Now.Add(-10 * time.Minute)
	asked := 0
	cfg.HeldStarts = func(_ context.Context, project string) ([]spec.HostQueued, error) {
		asked++
		return []spec.HostQueued{
			{Project: project, Agent: "builder-2", Reason: "limit, until 14:40 today (5-hour window resets): claude:work is at 100%", Since: at},
			{Project: project, Agent: "shop-lead", Reason: "machine cap 4 reached", Since: at},
		}, nil
	}
	s, err := read.New(cfg).Snapshot(t.Context(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for name, limit := range map[string]bool{"builder-2": true, "shop-lead": false} {
		if a := agents(t, s)[name]; a.State != "queued" || a.HeldByLimit != limit || a.Since == nil || !a.Since.Equal(at) {
			t.Errorf("%s: %s (%s), by a limit %v, since %v", name, a.State, a.Why, a.HeldByLimit, a.Since)
		}
	}
	if asked != 1 {
		t.Errorf("one request asked the held starts %d times", asked)
	}

	cfg.HeldStarts = func(context.Context, string) ([]spec.HostQueued, error) { return nil, errors.New("no answer") }
	if s, err = read.New(cfg).Snapshot(t.Context(), "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	said := false
	for _, u := range s.Unread {
		said = said || strings.Contains(u.What+u.Why, "held on this machine") && strings.Contains(u.What+u.Why, "no answer")
	}
	if a := agents(t, s)["shop-lead"]; !said || a.State == "queued" {
		t.Errorf("held starts not read: said %v, shop-lead %s", said, a.State)
	}
}
