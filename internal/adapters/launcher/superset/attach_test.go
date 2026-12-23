package superset

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Superset opens the agent's own workspace in its window, and the person's
// terminal has nothing to come back from. A workspace that is gone, and
// another launcher's handle, are errors.
//
// What it costs when this fails: a person is told of a key that leaves, and
// presses it in their own shell, or Superset shows another agent.
func TestAttachOpensTheWorkspaceInSuperset(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	l := &Launcher{Run: Exec, Records: t.TempDir()}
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
