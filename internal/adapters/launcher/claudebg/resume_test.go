package claudebg

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A parked session resumes as claude --bg --resume <session id>, under the
// id it had, and is skein's again: held, in its project's List, its record
// open. A resume with no --resume line, of another launcher's handle, or of
// a session skein has no record of, runs nothing.
//
// What it costs when this fails: a parked agent comes back as a session
// skein reads as a person's and starts a second one beside, or a resume
// starts a fresh conversation and the agent's context is lost.
func TestAParkedSessionResumesUnderItsOwnIdAndIsSkeinsAgain(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	ctx := t.Context()
	dir := isolate.TempDir(t)
	mine, err := h.Start(ctx, "acme", "builder-2", builder(dir))
	if err != nil {
		t.Fatal(err)
	}
	session := h.listed(t, mine.Key).SessionID
	if err := h.Close(ctx, mine, 0); err != nil {
		t.Fatal(err)
	}
	resume := spec.Command{Argv: []string{Name, "--resume", session, "--name=acme_builder-2"}, Dir: dir}
	before := len(h.calls(t))
	for name, refused := range map[string]func() (spec.Handle, error){
		"no --resume line": func() (spec.Handle, error) { return h.Resume(ctx, mine, builder(dir)) },
		"another launcher's handle": func() (spec.Handle, error) {
			return h.Resume(ctx, spec.NewHandle("tmux", "builder-2", mine.Key, nil), resume)
		},
		"a session with no record": func() (spec.Handle, error) {
			return h.Resume(ctx, spec.NewHandle(Name, "builder-2", "0a0a0a0a", nil), resume)
		},
	} {
		if got, err := refused(); err == nil {
			t.Errorf("a resume with %s: %+v, want it refused", name, got)
		}
	}
	if ran := h.calls(t); len(ran) != before {
		t.Fatalf("a refused resume still ran claude: %q", ran[before:])
	}
	got, err := h.Resume(ctx, mine, resume)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != mine.Key || got.Agent != "builder-2" || !strings.Contains(string(got.State), session) {
		t.Errorf("the resumed handle %+v (%s): want %s again, with session %s", got, got.State, mine.Key, session)
	}
	if want := "--bg --resume " + session + " --name=acme_builder-2"; h.calls(t)[before+1] != want { // after the list a start reads first
		t.Errorf("claude was called as %q, want %q", h.calls(t)[before+1], want)
	}
	if hold := h.held(t, got); hold != spec.HoldHeld {
		t.Errorf("the resumed session is %v, want held", hold)
	}
	if hs, err := h.List(ctx, "acme"); err != nil || !slices.Equal(keys(hs), []string{mine.Key}) {
		t.Errorf("List(acme) after the resume: %v, %v; want %s", keys(hs), err, mine.Key)
	}
	if outs, err := h.Outside(ctx, "acme"); err != nil || len(outs) != 0 {
		t.Errorf("Outside after the resume: %+v, %v; want none", outs, err)
	}
}
