package talk

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// wired is an event source holding events no spool file does, which keeps
// the kinds it was asked for.
type wired struct {
	events []spec.SpoolEvent
	kinds  *[]string
}

func (w wired) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return w.OfKind(project, "", from, to)
}

func (w wired) OfKind(_, kind string, _, _ time.Time) (spec.SpoolRead, error) {
	*w.kinds = append(*w.kinds, kind)
	return spec.SpoolRead{Events: w.events, Behind: []string{"no answer"}}, nil
}

// kept is an event source of the events it holds, of every kind, and of
// what it says it could not read.
type kept struct {
	events []spec.SpoolEvent
	unread []string
}

func (k *kept) Between(string, time.Time, time.Time) (spec.SpoolRead, error) {
	return spec.SpoolRead{Events: k.events, Unread: k.unread}, nil
}

// A focus the wired source holds and the spool's files do not is read, by
// asking for the turns' starts alone, and a source that is behind holds no
// agent the events don't.
//
// What it costs when this fails: once an event is only a row, the operator's
// focus is not seen and an agent's note cuts into it.
func TestAFocusTheWiredSourceHoldsIsRead(t *testing.T) { //nolint:paralleltest // it wires the build's one event source
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	var kinds []string
	src := wired{events: []spec.SpoolEvent{{Agent: "designer", TS: now.Add(-time.Minute), Kind: spool.TurnStart,
		Data: map[string]any{"head": "/skein:focus 1h"}}}, kinds: &kinds}
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return src }))
	d := paths.Dirs{State: isolate.TempDir(t)}
	if s := Read(d, "acme", "designer", now, 30*time.Minute); !s.With || s.Unread != "" {
		t.Errorf("the focused agent reads %+v", s)
	}
	if all := ReadAll(d, "acme", []string{"designer", "builder"}, now, 30*time.Minute); len(all) != 1 || !all["designer"].With {
		t.Errorf("the fleet reads %+v", all)
	}
	if len(kinds) != 2 || kinds[0] != spool.TurnStart || kinds[1] != spool.TurnStart {
		t.Errorf("the source was asked for %q", kinds)
	}
}
