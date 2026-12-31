package read_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// The context of now is what the agent's row says, though its transcripts
// say another figure, and one the row does not hold is unread with the
// reason, the roster's limit beside it. A past moment's is its transcripts',
// and asks for no row.
//
// What it costs when this fails: the app says an agent has room that status
// says is full, or a context nobody read shows as one that was (R5).
func TestTheContextOfNowIsTheAgentsRow(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	shown := func(c *spec.ShownContext, err error) func(context.Context, string) ([]spec.AgentShown, error) {
		return func(context.Context, string) ([]spec.AgentShown, error) {
			return []spec.AgentShown{{Agent: "hub", Context: c}}, err
		}
	}
	for _, c := range []struct {
		name      string
		shown     func(context.Context, string) ([]spec.AgentShown, error)
		used      int // 0 for unread
		limit     int
		what, why string
	}{
		{"the row's figure", shown(&spec.ShownContext{Used: new(99), Limit: 1000}, nil), 99, 1000, "hub's context", ""},
		{"unread in the row", shown(&spec.ShownContext{Limit: 1000, Why: "no reply in its transcripts"}, nil), 0, 1000, "hub's context", "no reply in its transcripts"},
		{"no context in the row yet", shown(nil, nil), 0, 400_000, "hub's context", "no round of its fleet has read it yet"},
		{"the rows not read", shown(nil, errors.New("skein is not up")), 0, 400_000, "the agents' context", "skein is not up"},
		{"no reader of the rows", nil, 0, 400_000, "the agents' context", "this view was started without a reader of the agents' rows"},
	} {
		cfg.Shown = c.shown
		s, err := read.New(cfg).Snapshot(bg, "acme", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		got := agents(t, s)["hub"].Context
		if got == nil || got.Limit != c.limit || (got.Used == nil) != (c.used == 0) || got.Used != nil && *got.Used != c.used {
			t.Errorf("%s: hub's context is %+v, want %d of %d", c.name, got, c.used, c.limit)
		}
		why := ""
		for _, u := range s.Unread {
			if u.What == c.what {
				why = u.Why
			}
		}
		if why != c.why {
			t.Errorf("%s: %q is unread for %q, want %q", c.name, c.what, why, c.why)
		}
	}

	asked := false
	cfg.Shown = func(context.Context, string) ([]spec.AgentShown, error) {
		asked = true
		return nil, nil
	}
	s, err := read.New(cfg).Snapshot(bg, "acme", readtest.Now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got := agents(t, s)["hub"].Context; asked || got == nil || got.Used == nil || *got.Used != 61105 {
		t.Errorf("an hour ago hub's context is %+v, want its transcript's 61105, and the rows asked for: %v", got, asked)
	}
}
