//go:build cgo

package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The session start Claude sends after a compaction starts and ends no turn:
// after each event of a compaction, automatic in mid-turn or by hand at the
// prompt, the session's last event and last turn are the ones before it, in
// the kept state and in the rows.
//
// What it costs when this fails: a seat that compacts in mid-turn reads idle
// until its next prompt, and may be parked at work.
func TestACompactionsSessionStartIsNoTurnOfTheSession(t *testing.T) {
	t.Parallel()
	type sent struct {
		kind, key, value string
		// turn is the kind read as the session's last event and last turn
		turn string
	}
	for name, events := range map[string][]sent{
		"automatic, in mid-turn": {
			{spec.SpoolSessionStart, "source", "startup", "session.start"},
			{"turn.start", "", "", "turn.start"},
			{"tool.before", "", "", "turn.start"},
			{"tool.after", "", "", "turn.start"},
			{"compact.before", "trigger", "auto", "turn.start"},
			{spec.SpoolSessionStart, "source", spec.SourceCompact, "turn.start"},
			{"compact.after", "trigger", "auto", "turn.start"},
			{"tool.before", "", "", "turn.start"},
		},
		"by hand, at the prompt": {
			{spec.SpoolSessionStart, "source", "startup", "session.start"},
			{"turn.start", "", "", "turn.start"},
			{"turn.end", "", "", "turn.end"},
			{"compact.before", "trigger", "manual", "turn.end"},
			{spec.SpoolSessionStart, "source", spec.SourceCompact, "turn.end"},
			{"compact.after", "trigger", "manual", "turn.end"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := fleetWriter(t)
			start := time.Now().Add(-time.Hour)
			for i, s := range events {
				e := spec.SpoolEvent{ID: fmt.Sprintf("e%02d", i), TS: start.Add(time.Duration(i) * time.Second), Project: "acme",
					Agent: "hub", Session: "s1", Kind: s.kind, Src: "hook"}
				if s.key != "" {
					e.Data = map[string]any{s.key: s.value}
				}
				if err := w.PutEvent(t.Context(), e, nil); err != nil {
					t.Fatal(err)
				}
				q := spec.LastHooksAsk{Project: "acme", Kinds: statusKinds, After: statusAfter, Turns: statusTurns,
					From: start.Add(-time.Minute), To: time.Now()}
				for read, f := range map[string]func() ([]spec.LastHook, error){
					"kept": func() ([]spec.LastHook, error) { return w.LastHooks(t.Context(), q) },
					"rows": func() ([]spec.LastHook, error) { return w.readLastHooks(t.Context(), q) },
				} {
					got, err := f()
					if err != nil || len(got) != 1 {
						t.Fatalf("%s, after event %d (%s): %+v, %v", read, i, s.kind, got, err)
					}
					if got[0].Kind != s.turn || got[0].Turn != s.turn {
						t.Errorf("%s, after event %d (%s): last %s, turn %s, want %s", read, i, s.kind, got[0].Kind, got[0].Turn, s.turn)
					}
				}
			}
		})
	}
}
