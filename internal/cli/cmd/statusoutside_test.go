package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Status says, beside an agent whose own process is gone while a
// process outside skein holds its session, how many notes wait and whose
// end they wait for, the plan's reading of the holder. An agent that still
// runs, or that nothing else holds, gets no such line.
//
// What it costs when this fails: notes sit in an inbox that status shows as
// plain, and nobody learns they are waiting on a process a person started.
func TestStatusCountsTheNotesAnOutsideHolderKeepsWaiting(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	for _, text := range []string{"B-1 is yours", "and B-2"} {
		if err := inbox.Post(envDirs(t), "acme", "builder", inbox.Note{From: "hub", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	own, outside := 41, 52
	swap(t, &liveness, spec.Liveness(func(pid int, _ string) spec.Tri {
		if pid == own {
			return spec.No
		}
		return spec.Yes
	}))
	reads := []spec.SessionRead{{Record: spec.Session{SessionID: "s-1", PID: outside}}}
	bound := &state.Binding{SessionID: "s-1", PID: &own}

	got := (statusRead{dirs: envDirs(t)}).withOutside("", "acme", "builder", reads, "s-1", bound)
	for _, want := range []string{"2 notes held", "pid 52"} {
		if !strings.Contains(got, want) {
			t.Errorf("own process gone, another holds: %q lacks %q", got, want)
		}
	}
	if got := (statusRead{dirs: envDirs(t)}).withOutside("idle", "acme", "builder", nil, "s-1", bound); got != "idle" {
		t.Errorf("nothing holds the session: %q, want the note as it was", got)
	}
	swap(t, &liveness, spec.Liveness(func(int, string) spec.Tri { return spec.Yes }))
	if got := (statusRead{dirs: envDirs(t)}).withOutside("", "acme", "builder", reads, "s-1", bound); got != "" {
		t.Errorf("its own process runs: %q, want none", got)
	}
}
