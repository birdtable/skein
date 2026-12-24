package acceptance

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Through the binary, over a quiet fleet the Engine's worker runs: the first
// status to find the kept reading stale reads live, and a status after it,
// within spec.ReadingStaleAfter, is answered from a reading the worker built
// for that first one. The safety round is put an hour off, so nothing else
// builds one.
//
// What it costs when this fails: on a quiet fleet every status and send reads
// the whole fleet itself, over a second each, until the safety round.
func TestASecondReadOfAQuietFleetIsAnsweredFromAKeptReading(t *testing.T) {
	t.Parallel()
	run, env, _ := keptFleet(t)
	fleets := engineFleets(t, env)
	if len(fleets) != 1 {
		t.Fatalf("the Engine owns %+v, want tidy alone", fleets)
	}
	roster, err := os.ReadFile(fleets[0].File)
	if err != nil {
		t.Fatal(err)
	}
	// the watch reads the changed roster in a round, and waits an hour after it
	if err := os.WriteFile(fleets[0].File, append(roster, "\n[sweep]\nevery = \"1h\"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}

	each := time.NewTicker(time.Second)
	defer each.Stop()
	for end := time.Now().Add(time.Minute); ; <-each.C {
		r := run("fleet", "show")
		if strings.Contains(firstLine(r.Stdout), "old, past 15s: read live") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("status never found the quiet fleet's reading stale within a minute:\n%s", r.Out())
		}
	}
	// a young reading says nothing on fleet show at rest, so skein agent is asked
	for end := time.Now().Add(spec.ReadingStaleAfter); ; <-each.C {
		r := run("agent")
		if strings.Contains(firstLine(r.Stdout), "the fleet, as the Engine read it") {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("no skein agent within %s of the one that read live was answered from a kept reading:\n%s", spec.ReadingStaleAfter, r.Out())
		}
	}
}
