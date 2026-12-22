package loop

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// stand is a Stand whose worktree holds unsaved, and which keeps what it
// was told to do. What a test does not reach is left unbuilt.
type stand struct {
	Stand
	unsaved string
	done    []string
}

func (s *stand) Unsaved(context.Context, string, bool) (string, spec.Settled) {
	return s.unsaved, spec.Settled{}
}
func (*stand) Delivered(string, Request) bool                              { return true }
func (*stand) Live(context.Context, string, string) (contract.State, bool) { return "", false }
func (s *stand) Log(_ context.Context, _ string, _ Event, reason string, _ *int) {
	s.done = append(s.done, "log "+reason)
}
func (s *stand) Refuse(context.Context, string, Request) { s.done = append(s.done, "refuse") }
func (s *stand) Clear(context.Context, string)           { s.done = append(s.done, "clear") }
func (s *stand) Rebind(context.Context, string, string)  { s.done = append(s.done, "rebind") }
func (*stand) Change(string, ...any)                     {}
func (*stand) Attn(string)                               {}
func (s *stand) Retire(_ context.Context, _ spec.Handle, p spec.Settled) error {
	if p.StoodDown {
		s.done = append(s.done, "retire")
	}
	return nil
}
func (s *stand) Prune(context.Context, Stopping, bool) { s.done = append(s.done, "prune") }

// closes is a launcher that counts its closes.
type closes struct {
	spec.Launcher
	n int
}

func (c *closes) Close(context.Context, spec.Handle, time.Duration) error { c.n++; return nil }

// A settled stand-down closes only a clean, pushed tree (R3): an unsaved
// one is refused and left running, and a clean one is closed, retired and
// pruned.
//
// What it costs when this fails: a session is closed over work no remote
// holds.
func TestAStopClosesOnlyACleanTree(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		unsaved string
		closed  int
		done    []string
	}{
		{"1 path not committed", 0, []string{"log refused stop: 1 path not committed", "refuse"}},
		{"", 1, []string{"rebind", "clear", "log closed: stood down clean", "retire", "prune"}},
	} {
		s, l := &stand{unsaved: c.unsaved}, &closes{}
		fl := &Crew{Stand: s, Launcher: l, World: plan.World{Observed: map[string]plan.Observed{"builder": {Held: true, State: contract.Idle}}}}
		out := fl.CloseStopped(t.Context(), Stopping{Name: "builder"})
		if out.Closed != (c.closed == 1) || l.n != c.closed || !slices.Equal(s.done, c.done) {
			t.Errorf("unsaved %q: %+v, %d closes, did %q", c.unsaved, out, l.n, s.done)
		}
	}
}
