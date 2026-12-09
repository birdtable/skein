package observe

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// held is an event source that holds one refusal no spool file does.
type held struct{ at time.Time }

func (h held) Between(string, time.Time, time.Time) (spec.SpoolRead, error) {
	return spec.SpoolRead{Events: []spec.SpoolEvent{{
		Kind: event.GuardDecision, Agent: "builder", TS: h.at, Data: map[string]any{"rule": "Bash(a)"},
	}}}, nil
}

// Status counts a refusal the wired event source holds, whether or not a
// spool file has it.
//
// What it costs when this fails: once the spool is gone, status shows no
// refusals and a rule that keeps stopping an agent is never seen.
func TestARefusalTheWiredSourceHoldsIsCounted(t *testing.T) { //nolint:paralleltest // serial: it wires the process's event source
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	spec.RegisterEvents(func(string) spec.EventSource { return held{now} })
	type agent struct {
		name   string
		denied []Denial
	}
	agents := []agent{{name: "builder"}}
	MarkDenied(paths.Dirs{State: isolate.TempDir(t)}, "acme", now, agents, func(a *agent) (string, *[]Denial) { return a.name, &a.denied })
	if want := []Denial{{"Bash(a)", 1}}; !slices.Equal(agents[0].denied, want) {
		t.Errorf("builder's refusals: %v, want %v", agents[0].denied, want)
	}
}
