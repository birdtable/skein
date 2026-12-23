package tmux

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Beside opens a detached window in the agent's own session, in the
// folder and with the environment given, its target exact, and names
// another launcher's handle without running tmux.
//
// What it costs when this fails: a worktree's setup step runs in no
// folder, or in a session of its own that status lists as one skein did
// not start, or waits on the agent's start.
func TestBesideOpensAWindowInTheAgentsSession(t *testing.T) {
	t.Parallel()
	r := &recorder{}
	tm := &Launcher{Run: r.run}
	h := spec.NewHandle(tm.Name(), "builder-2", "acme_builder-2", nil)
	err := tm.Beside(t.Context(), h, "/w/builder-2", map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"}, []string{"/bin/skein", "warm", "--apply"})
	want := "tmux new-window -d -t '=acme_builder-2:' -c /w/builder-2 -e SKEIN_AGENT=builder-2 -e SKEIN_PROJECT=acme -- sh -c 'umask g-w,o-w; exec \"$@\"' sh /bin/skein warm --apply"
	if err != nil || len(r.ran) != 1 || r.ran[0] != want {
		t.Errorf("Beside: %v\nran %q\nwant %q", err, r.ran, want)
	}
	other := spec.NewHandle("superset", "builder-2", "ws-1", nil)
	if err := tm.Beside(t.Context(), other, "/w", nil, []string{"x"}); err == nil || len(r.ran) != 1 {
		t.Errorf("another launcher's handle: %v, ran %q", err, r.ran)
	}
}
