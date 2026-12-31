package statusread

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An agent with an event the Engine has not taken in yet has no word an
// audit may use, and one beside it keeps its own.
//
// What it costs when this fails: an event that waited out a slow Engine is
// counted as one that was never told, and the count never stays at zero.
func TestAnAgentWithAnEventPendingHasNoWordForTheAudit(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	now := time.Now()
	late := spec.SpoolEvent{Project: "tidy", Agent: "a1", Session: "s-a1", Kind: spec.SpoolTurnEnd, Src: "hook", TS: now.Add(-time.Second)}
	if _, err := unsent.Hold(d.State, unsent.Filled(late)); err != nil {
		t.Fatal(err)
	}
	in := Input{Ledger: &ledger.Taken{}}
	var reads []spec.SessionRead
	for i, name := range []string{"a1", "a2"} {
		in.Members = append(in.Members, Member{Name: name})
		reads = append(reads, spec.SessionRead{Record: spec.Session{SessionID: "s-" + name, PID: 7 + i, Status: spec.StatusIdle}, Source: spec.SourceList})
	}
	alive := func(int, string) spec.Tri { return spec.Yes }
	in.Gathered = gathered(t, in, reads, nil)
	got := Reader{Dirs: d, Project: "tidy", Alive: alive, Holder: alive, Now: func() time.Time { return now }}.Report(t.Context(), in)
	if len(got.Agents) != 2 || got.Agents[0].Says != contract.Unknown || got.Agents[1].Says != contract.Idle {
		t.Errorf("read %+v, want a1's word unknown and a2 idle", got.Agents)
	}
}
