package statusread

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Status says, beside an agent whose own process is gone while a
// process outside skein holds its session, how many notes wait and whose
// end they wait for, the plan's reading of the holder. An agent that still
// runs, or that nothing else holds, gets no such line.
//
// What it costs when this fails: notes sit in an inbox that status shows as
// plain, and nobody learns they are waiting on a process a person started.
func TestStatusCountsTheNotesAnOutsideHolderKeepsWaiting(t *testing.T) { //nolint:paralleltest // serial: it wires the process-wide inbox port
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	home := isolate.TempDir(t)
	d := paths.Dirs{Home: home, State: home, Data: home, Config: home}
	for _, text := range []string{"B-1 is yours", "and B-2"} {
		if err := inbox.Post(t.Context(), d, "acme", "builder", inbox.Note{From: "hub", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	own, outside := 41, 52
	r := Reader{Dirs: d, Project: "acme", Alive: func(pid int, _ string) spec.Tri {
		if pid == own {
			return spec.No
		}
		return spec.Yes
	}}
	reads := []spec.SessionRead{{Record: spec.Session{SessionID: "s-1", PID: outside}}}
	bound := &state.Binding{SessionID: "s-1", PID: &own}

	got := r.withOutside("", "builder", reads, "s-1", bound)
	for _, want := range []string{"2 notes held", "pid 52"} {
		if !strings.Contains(got, want) {
			t.Errorf("own process gone, another holds: %q lacks %q", got, want)
		}
	}
	if got := r.withOutside("idle", "builder", nil, "s-1", bound); got != "idle" {
		t.Errorf("nothing holds the session: %q, want the note as it was", got)
	}
	r.Alive = func(int, string) spec.Tri { return spec.Yes }
	if got := r.withOutside("", "builder", reads, "s-1", bound); got != "" {
		t.Errorf("its own process runs: %q, want none", got)
	}
}
