package hook

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/phase"
)

// A panic in a hook fails the way its kind of hook fails: a recording entry
// notes guard.unread
// and exits 0, a closed guard denies and names itself.
//
// What it costs when this fails: a recording hook that panics exits 2 with a
// stack trace, which wakes the agent with Go's output; a guard that panics
// denies with no reason, or lets the command through.
func TestAPanicFailsAsR9Says(t *testing.T) {
	t.Run("a recording handler", func(t *testing.T) {
		x := newFixture(t, "builder-2", "building")
		x.d.Bind = func(paths.Dirs, state.Binding) error { panic("binding exploded") }
		if code := x.run("SessionStart", "", `{"session_id":"s1","source":"startup"}`); code != 0 {
			t.Fatalf("exit %d, want 0", code)
		}
		var unread []spec.SpoolEvent
		for _, e := range x.events {
			if e.Kind == spec.SpoolGuardUnread {
				unread = append(unread, e)
			}
		}
		if len(unread) != 1 || !strings.Contains(unread[0].Str("reason"), "binding exploded") {
			t.Errorf("want one guard.unread naming the panic, got %v", x.kinds())
		}
		if x.err.Len() != 0 {
			t.Errorf("a recording hook wrote %q to stderr, which wakes the agent", x.err.String())
		}

		// A-28: the panic's words pass the binary's shapes before they are
		// recorded, so a GitHub Action's ghs_ token is masked under gitleaks' id.
		token := "gh" + "s_" + strings.Repeat("A", 36) // built here, so no scanner finds a token in the source
		y := newFixture(t, "builder-2", "building")
		y.d.Bind = func(paths.Dirs, state.Binding) error { panic("binding exploded with " + token) }
		y.run("SessionStart", "", `{"session_id":"s1","source":"startup"}`)
		masked := false
		for _, e := range y.events {
			if r := e.Str("reason"); e.Kind == spec.SpoolGuardUnread {
				masked = !strings.Contains(r, token) && strings.Contains(r, "[redacted: github-app-token]")
			}
		}
		if !masked {
			t.Errorf("the guard.unread reason does not mask a ghs_ token: %v", y.events)
		}
	})
	t.Run("the gate", func(t *testing.T) {
		x := newFixture(t, "builder-2", "building")
		x.d.Phase = func(*formation.Formation) (phase.Source, error) { panic("phase exploded") }
		x.run("PreToolUse", GuardGate, `{"tool_name":"Bash","tool_input":{"command":"git push origin main"}}`)
		if !strings.Contains(x.out.String(), "skein: the guard failed: phase exploded") {
			t.Errorf("the deny does not name the guard's failure: %q", x.out.String())
		}
	})
}
