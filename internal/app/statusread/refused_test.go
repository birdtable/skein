package statusread

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The row of an agent whose last call was refused says so.
//
// What it costs when this fails: status shows a seat stopped by a refusal as
// plain idle.
func TestTheRowSaysARefusedLastCall(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 3, 9, 1, 0, 0, time.UTC)
	at := now.Add(-time.Minute)
	in := Input{Ledger: &ledger.Taken{}, Untrusted: func(string) string { return "" },
		Members:    []Member{{Name: "a1"}},
		Candidates: []contract.Candidate{{Agent: "a1", MintedID: "s1"}},
		Reads:      []spec.SessionRead{{Record: spec.Session{SessionID: "s1", PID: 7, Status: spec.StatusIdle}, Source: spec.SourceList}},
		Hooks: func(paths.Dirs, string, map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
			return map[string]*contract.HookReading{"s1": {Session: "s1", Turn: contract.HookTurnEnd, TurnAt: at, Asked: now,
				Refused: &spec.RefusedCall{Tool: "Bash", Rule: "acme-rule", At: at}}}, nil
		}}
	alive := func(int, string) spec.Tri { return spec.Yes }
	got := Reader{Dirs: paths.Dirs{State: isolate.TempDir(t)}, Project: "tidy", Alive: alive, Holder: alive,
		Now: func() time.Time { return now }}.Report(t.Context(), in)
	want := "its last call was refused, 09:00Z (Bash; acme-rule)"
	if len(got.Agents) != 1 || !strings.Contains(got.Agents[0].Note, want) {
		t.Errorf("read %+v, want a note with %q", got.Agents, want)
	}
}
