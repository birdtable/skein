package statusread

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Status asks what to say of a running agent's Remote Control link with what
// the ledger holds of its own run and its session's own record, puts the
// answer on its note, and asks nothing of an agent that does not run.
//
// What it costs when this fails: an agent a switch of account cut off is not
// named, or one agent's lost link is said of another.
func TestStatusNotesARunningAgentsRemoteLink(t *testing.T) {
	t.Parallel()
	in := Input{Ledger: &ledger.Taken{Lines: []ledger.Line{
		{Agent: "hub", Action: ledger.Started, Account: "first"}, {Agent: "hub", Action: ledger.Unlinked, Account: "second", Reason: "why"},
		{Agent: "builder", Action: ledger.Started, Account: "first"}, {Agent: "down", Action: ledger.Unlinked, Account: "second", Reason: "why"}}},
		Hooks: func(paths.Dirs, string, map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
			return nil, nil
		},
		Words: Words{Link: func(agent string, r ledger.Runs, version, link string) string {
			return agent + " " + r.RanOn + " " + r.UnlinkedOn + " " + version + " " + link
		}},
		Untrusted: func(string) string { return "" }}
	for i, name := range []string{"hub", "builder", "down"} {
		in.Members = append(in.Members, Member{Name: name})
		if name == "down" {
			continue
		}
		in.Candidates = append(in.Candidates, contract.Candidate{Agent: name, MintedID: "s-" + name})
		in.Reads = append(in.Reads, spec.SessionRead{Source: spec.SourceList,
			Record: spec.Session{SessionID: "s-" + name, PID: 7 + i, Status: spec.StatusIdle, Version: "2.1.355", RemoteLink: "l-" + name}})
	}
	alive := func(int, string) spec.Tri { return spec.Yes }
	got := Reader{Dirs: paths.Dirs{State: isolate.TempDir(t)}, Project: "acme", Alive: alive, Holder: alive, Now: time.Now}.Report(t.Context(), in)
	want := map[string]string{"hub": "hub first second 2.1.355 l-hub", "builder": "builder first  2.1.355 l-builder", "down": ""}
	for _, a := range got.Agents {
		if a.Note != want[a.Name] {
			t.Errorf("%s: note %q, want %q", a.Name, a.Note, want[a.Name])
		}
	}
	if len(got.Agents) != len(want) {
		t.Errorf("read %+v", got.Agents)
	}
}
