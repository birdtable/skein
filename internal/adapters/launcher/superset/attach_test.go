package superset

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Superset opens the agent's own workspace in its window, and the person's
// terminal has nothing to come back from. A workspace that is gone, and
// another launcher's handle, are errors.
//
// What it costs when this fails: a person is told of a key that leaves, and
// presses it in their own shell, or Superset shows another agent.
func TestAttachOpensTheWorkspaceInSuperset(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	l := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
	h, err := l.Start(t.Context(), "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Back(t.Context(), h); got != "" {
		t.Errorf("Back is %q, want none", got)
	}
	if err := l.Attach(t.Context(), h, spec.Terminal{}); err != nil {
		t.Error(err)
	}
	if got := calledSuperset(t, dir); !strings.Contains(got, "workspaces open "+h.Key+" --local") {
		t.Errorf("Superset was not asked to open %s:\n%s", h.Key, got)
	}
	gone, other := h, h
	gone.Key, other.Launcher = "ws-none", "tmux"
	for _, h := range []spec.Handle{gone, other} {
		if err := l.Attach(t.Context(), h, spec.Terminal{}); err == nil {
			t.Errorf("%s's %s was opened", h.Launcher, h.Key)
		}
	}
}

// Where a session shows is named as the sidebar has it: the workspace skein
// made for the agent, and the agent's tab. A handle that does not say whose
// fleet names nothing.
//
// What it costs when this fails: a person is sent to a workspace that is not
// there.
func TestShownNamesTheWorkspaceAndTheTab(t *testing.T) {
	t.Parallel()
	l := &Launcher{}
	for _, c := range []struct{ fleet, want string }{{"acme", "workspace acme-hub, tab hub"}, {"", ""}} {
		if got := l.Shown(spec.NewHandle("superset", "hub", "ws", supersetState{Project: c.fleet})); got != c.want {
			t.Errorf("fleet %q: Shown is %q, want %q", c.fleet, got, c.want)
		}
	}
}
