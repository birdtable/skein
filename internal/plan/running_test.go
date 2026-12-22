package plan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The plan read hub down, and by the time its start launches
// hub runs again, by a resume or a wake skein made, or by a hand-run
// `claude --resume` in another launcher. The start asks who runs hub at the
// launch, and launches nothing while a process holds its session or its
// name: the start is held, logged once, and the next round reads again. A
// reading that fails refuses the launch (R4, R9).
//
// What it costs when this fails: two sessions of one name in one worktree
// racing on its branch, or two processes appending to one transcript.
func TestAStartLaunchesNothingWhileTheAgentRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const s1 = "918a89bc-1111-4111-8111-111111111111"
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	obs := map[string]Observed{"hub": {Session: s1}}
	p := Plan{Project: "acme", Actions: []Action{{Do: Resume, Agent: "hub", Reason: "a note waits for it"}}}
	type ask struct{ dir, session string }
	var asked []ask
	run := func(held string, err error) *applied {
		x := &applied{l: fakelauncher.New()}
		d := x.deps()
		d.Running = func(_ context.Context, _ spec.Runtime, _, dir, session string) (string, error) {
			asked = append(asked, ask{dir, session})
			return held, err
		}
		res := Apply(ctx, p, agents, obs, d)
		if len(res) != 1 {
			t.Fatalf("%+v", res)
		}
		x.lines = append(x.lines, spec.LedgerLine{Reason: res[0].Err, Action: "result"})
		return x
	}

	x := run("pid 79564", nil)
	if len(x.l.Calls) != 0 {
		t.Errorf("launched beside pid 79564: %v", x.l.Calls)
	}
	if len(asked) != 1 || asked[0] != (ask{"/w/hub", s1}) {
		t.Errorf("asked %+v", asked)
	}
	var acts []string
	for _, l := range x.lines {
		acts = append(acts, l.Action)
	}
	if strings.Join(acts, " ") != ledger.Queued+" result" || !strings.Contains(x.lines[0].Reason, "already running: hub's session is live in pid 79564") {
		t.Errorf("logged %+v", x.lines)
	}

	x = run("", errors.New("ps: no"))
	if len(x.l.Calls) != 0 || !strings.Contains(x.lines[len(x.lines)-1].Reason, "could not read who runs hub as it launched") {
		t.Errorf("an unread check launched, or said %+v (calls %v)", x.lines, x.l.Calls)
	}

	x = run("", fmt.Errorf("the machine's claude command lines %w", &spec.SlowRead{Took: 15002 * time.Millisecond, Bound: 15 * time.Second}))
	if len(x.l.Calls) != 0 || len(x.lines) != 3 || x.lines[0].Reason != "its launch check's read waited 15.002s, its bound 15s" ||
		!strings.HasSuffix(x.lines[1].Reason, "the machine's claude command lines took longer than 15s to read") {
		t.Errorf("a slow check launched, or logged %+v (calls %v)", x.lines, x.l.Calls)
	}

	x = run("", nil)
	if strings.Join(x.l.Calls, "; ") != "start hub" || x.lines[0].Action != ledger.Resumed {
		t.Errorf("none running: calls %v, lines %+v", x.l.Calls, x.lines)
	}
}

// A restart is made on the round's reading that the agent's process has
// ended, and that reading may be wrong by the time it acts: the agent was
// resumed in its pane since, or by hand. Its pane is closed only after the
// launch's read finds no session of the agent's running: while one
// runs, nothing is closed and nothing launched, and the restart is held.
//
// What it costs when this fails: the restart closes the pane of a session
// that runs, killing it mid turn (R3).
func TestARestartClosesNoPaneWhileTheAgentRuns(t *testing.T) {
	t.Parallel()
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	obs := map[string]Observed{"hub": {Dead: true, Handle: spec.Handle{Agent: "hub", Launcher: "fake", Key: "hub-1", Version: spec.HandleVersion}}}
	p := Plan{Project: "acme", Actions: []Action{{Do: Restart, Agent: "hub", Reason: "its process exited"}}}
	run := func(held string) []string {
		x := &applied{l: fakelauncher.New()}
		d := x.deps()
		d.Running = func(context.Context, spec.Runtime, string, string, string) (string, error) { return held, nil }
		Apply(t.Context(), p, agents, obs, d)
		return x.l.Calls
	}
	if calls := run("pid 79564"); len(calls) != 0 {
		t.Errorf("believed dead, read running: %v", calls)
	}
	if calls := strings.Join(run(""), "; "); calls != "close hub; start hub" {
		t.Errorf("read dead again: %v", calls)
	}
}
