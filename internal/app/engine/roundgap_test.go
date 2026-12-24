package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// skein engine says how long each fleet's loop waits after its last round,
// in words and in --json, and nothing of a loop that has made none.
//
// What it costs when this fails: a person who sees a turn's end acted on half
// a minute later can't tell a loop that waits from one that hangs.
func TestLookSaysTheWaitBetweenRounds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.Local)
	loop := func(fleet string, walls ...float64) spec.EngineProcess {
		p := spec.EngineProcess{Role: spec.ProcessLoop, PID: 100, Fleet: fleet}
		for _, w := range walls {
			p.Rounds = append(p.Rounds, spec.EngineRound{At: now, WallMS: w})
		}
		return p
	}
	ps := []spec.EngineProcess{{Role: spec.ProcessEngine, PID: 100}, loop("acme", 100, 8500), loop("tidy", 60000, 210), loop("new")}
	got, err := Look(t.Context(), looks{run: spec.EngineOwnRun{StartedAt: now, Processes: ps},
		ks: []spec.Keeping{{Fleet: "acme"}, {Fleet: "tidy"}, {Fleet: "new"}}}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	want := "Wait between rounds\n  acme     17.0 s, after a last round of 8.5 s\n  tidy     5.0 s, after a last round of 0.2 s\n" +
		"  a command, a message kept for an agent and the end of a stand-down do not wait for it\n"
	if said := strings.Join(got.Lines(), "\n"); !strings.Contains(said, want) {
		t.Errorf("missing %q:\n%s", want, said)
	}
	if len(got.Fleets) != 3 {
		t.Fatalf("%d fleets in --json, want 3", len(got.Fleets))
	}
	if a, b, none := got.Fleets[0].RoundGapS, got.Fleets[1].RoundGapS, got.Fleets[2].RoundGapS; a == nil || *a != 17 || b == nil || *b != 5 || none != nil {
		t.Errorf("round_gap_s in --json: %v %v %v, want 17, 5 and null", a, b, none)
	}
}
