//go:build cgo

package acceptance

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// With the Engine stopped and nothing that needs it, a person's typed
// commands, one of each kind: help stands alone, status reads the present
// and says the Engine is down in its count line alone, its JSON not at all,
// and none of them starts it; an agent's read of
// the past starts nothing and says the past is unread; a person's starts it
// and says so in one line, and starts nothing the second time; and start,
// which acts, says how long the Engine's start took. The hook's refusal is
// TestWithSkeinNotUpAToolCallIsRefusedAndNothingIsWritten's.
//
// What it costs when this fails: a person must start the Engine by hand
// before they can ask what happened, a look at the fleet starts a program
// or warns of one nothing needs, or an agent starts the Engine.
func TestATypedCommandStartsTheEngineOnlyWhereItNeedsIt(t *testing.T) {
	t.Parallel()
	env, run := engineless(t, true)
	t.Cleanup(func() { // a read of the past names no pid to end
		if err := enginetest.End(t, env); err != nil {
			t.Error(err)
		}
	})
	socket := filepath.Join(env["XDG_STATE_HOME"], "skein", "engine", "socket") // an Engine that started records it
	for _, c := range []struct {
		line  []string
		opens string // the count line, before anything else
		not   []string
	}{
		{[]string{"help"}, "", []string{"Engine started", "isn't running", "does not answer", "unread"}}, // help lists skein engine, so it may name it
		{[]string{"fleet", "show"}, "tidy   Engine not started\n", []string{"Engine", "skein-engine", "unread"}},
		{[]string{"fleet", "show", "--json"}, "", []string{"Engine", "skein-engine", "unread"}},
	} {
		r, name := pastSlowGit(func() clitest.Result { return run(c.line...) }), strings.Join(c.line, " ")
		if r.Code != 0 {
			t.Errorf("%s with the Engine stopped: exit %d, want 0:\n%s", name, r.Code, r.Out())
		}
		under, ok := strings.CutPrefix(r.Out(), c.opens)
		if !ok {
			t.Errorf("%s with the Engine stopped does not open on %q:\n%s", name, c.opens, r.Out())
		}
		for _, w := range c.not {
			if strings.Contains(under, w) {
				t.Errorf("%s with the Engine stopped says %q:\n%s", name, w, r.Out())
			}
		}
		if _, err := os.Stat(socket); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s started the Engine: its socket's record %s: %v", name, socket, err)
		}
	}
	agents := maps.Clone(env)
	agents["SKEIN_AGENT"], agents["SKEIN_PROJECT"] = "builder-1", "tidy"
	past := []string{"job", "history"}
	if r := clitest.RunIn(t, isolate.TempDir(t), agents, past...); r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "unread: the Engine isn't running; a person's command starts it") {
		t.Errorf("an agent's job history: exit %d, want 4 and unread:\n%s", r.Code, r.Out())
	}
	r := run(past...)
	if r.Code != 0 || strings.Count(r.Out(), "Engine started to read the history (") != 1 || strings.Contains(r.Stdout, "Engine started") {
		t.Fatalf("a person's job history: exit %d, want the start said once, on stderr:\n%s", r.Code, r.Out())
	}
	if r := run(past...); r.Code != 0 || strings.Contains(r.Out(), "Engine started") {
		t.Errorf("job history with the Engine up: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("engine", "stop", "--apply"); r.Code != 0 {
		t.Fatalf("engine stop: exit %d:\n%s", r.Code, r.Out())
	}
	r = run("agent", "start", "builder-1", "--apply")
	stopsTheEngines(t, r.Out())
	if r.Code != 0 || !strings.Contains(r.Out(), "Engine started (") {
		t.Errorf("a person's start: exit %d, want the Engine's start and its time said:\n%s", r.Code, r.Out())
	}
}
