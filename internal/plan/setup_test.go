package plan

import (
	"context"
	"errors"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// A start that names a setup step starts it beside the session it just
// made, given that session, and its line says so; a step that could not
// start is said on the start's line, and the session runs on.
//
// What it costs when this fails: the session waits on an install, the
// install never runs in a fresh worktree, or a failed one is nowhere in
// the log.
func TestAStartsSetupStepStartsBesideItsSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	agents := []Agent{agent("b1", "builder", "", "", 0, 0), agent("b2", "builder", "", "", 1, 0)}
	d := x.deps()
	var beside []string
	d.Setup = func(_ context.Context, h spec.Handle, s workspace.Setup) error {
		if s.Agent == "b2" {
			return errors.New("fake runs nothing beside a session")
		}
		beside = append(beside, h.Agent+" "+s.Dir)
		return nil
	}
	p := Plan{Project: "acme", Actions: []Action{
		{Do: Start, Agent: "b1", Reason: "declared, not running", Setup: &workspace.Setup{Project: "acme", Agent: "b1", Repo: "me/acme", Dir: "/a/b1"}},
		{Do: Start, Agent: "b2", Reason: "declared, not running", Setup: &workspace.Setup{Project: "acme", Agent: "b2", Repo: "me/acme", Dir: "/a/b2"}},
	}}
	res := Apply(ctx, p, agents, nil, d)
	if len(res) != 2 || res[0].Did != ledger.Started || res[1].Did != ledger.Started {
		t.Fatalf("%+v", res)
	}
	if strings.Join(beside, "; ") != "b1 /a/b1" {
		t.Errorf("beside: %v", beside)
	}
	var log []string
	for _, l := range x.lines {
		log = append(log, l.Action+" "+l.Agent+": "+l.Reason)
	}
	want := "started b1: declared, not running; its setup step started beside it|" +
		"started b2: declared, not running; its setup step was not started: fake runs nothing beside a session"
	if got := strings.Join(log, "|"); got != want {
		t.Errorf("log:\n%s\nwant\n%s", got, want)
	}
}

// leaving is a launcher whose start left an old terminal of b1's open.
type leaving struct{ spec.Launcher }

func (leaving) Left(_, agent string) []string {
	if agent == "b1" {
		return []string{"terminal t1: node runs in it"}
	}
	return nil
}

// An old terminal a start left open is named in the start's own line.
//
// What it costs when this fails: a tab under the agent's name stays open and
// nothing says whose it is or why.
func TestAStartNamesTheTerminalItLeft(t *testing.T) {
	t.Parallel()
	x := &applied{l: fakelauncher.New()}
	d := x.deps()
	d.Launcher = leaving{d.Launcher}
	p := Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "b1", Reason: "declared, not running"}, {Do: Start, Agent: "b2", Reason: "declared, not running"}}}
	Apply(t.Context(), p, []Agent{agent("b1", "builder", "", "", 0, 0), agent("b2", "builder", "", "", 1, 0)}, nil, d)
	var log []string
	for _, l := range x.lines {
		log = append(log, l.Agent+": "+l.Reason)
	}
	want := "b1: declared, not running; left open its old terminal t1: node runs in it|b2: declared, not running"
	if got := strings.Join(log, "|"); got != want {
		t.Errorf("log:\n%s\nwant\n%s", got, want)
	}
}
