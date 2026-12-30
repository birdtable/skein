package plan

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/app/lifecycle/hooknotice"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hooked is a spec.HookReader whose one finding is /w/b1's pre-commit hook,
// a lefthook shim with no lefthook on the PATH; every other folder is fine.
type hooked struct{}

func (hooked) HookFindings(_ context.Context, dir, _ string) ([]spec.HookFinding, error) {
	if filepath.ToSlash(dir) != "/w/b1" {
		return nil, nil
	}
	return []spec.HookFinding{{Hook: "pre-commit", Path: ".git/hooks/pre-commit", Kind: spec.HookNeedsProgram, Need: "lefthook"}}, nil
}

// leads is a spec.Inbox that keeps each note posted, by agent.
type leads struct{ notes map[string][]spec.InboxNote }

func (l *leads) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	l.notes[agent] = append(l.notes[agent], n)
	return nil
}

func (l *leads) Pending(_, _, agent string) (int, error) { return len(l.notes[agent]), nil }

// A start whose agent's repo has a hook that cannot run for want of a
// program tells the agent's lead, through its inbox, naming the agent and
// the program, and the start stands; a second start of it with the same
// hook tells nobody again. An agent whose repo's hooks are fine
// tells nobody.
//
// What it costs when this fails: an agent's commits fail at a hook for a
// missing program and its lead learns why only by asking, or is told at
// every start until the notes are ignored.
func TestApplyTellsTheLeadOnceOfAHookThatCannotRun(t *testing.T) { //nolint:paralleltest // serial: it wires the build's hook reader and inbox
	ctx := context.Background()
	in := &leads{notes: map[string][]spec.InboxNote{}}
	t.Cleanup(spec.RegisterInbox(in))
	t.Cleanup(spec.RegisterHooks(hooked{}))
	x := &applied{l: fakelauncher.New()}
	d := x.deps()
	d.Dirs = paths.Dirs{State: isolate.TempDir(t)}
	d.Hooks = func(ctx context.Context, s spec.HookStart) error {
		_, err := hooknotice.Start(ctx, d.Dirs, hooknotice.Starting{Project: s.Project, Agent: s.Agent, Repo: s.Dir, Lead: s.Lead, Dir: s.Dir, Path: s.Path, Now: s.Now})
		return err
	}
	agents := []Agent{agent("b1", "builder", "core", "lead-a", 0, 0), agent("b2", "builder", "core", "lead-a", 1, 0)}
	p := Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "b1", Reason: "declared, not running"}, {Do: Start, Agent: "b2", Reason: "declared, not running"}}}
	for i := range 2 {
		d.Launcher = fakelauncher.New()
		for _, r := range Apply(ctx, p, agents, nil, d) {
			if r.Err != "" {
				t.Fatalf("start %d: %+v", i+1, r)
			}
		}
	}
	got := in.notes["lead-a"]
	if len(got) != 1 || !strings.Contains(got[0].Text, "b1") || !strings.Contains(got[0].Text, "lefthook") {
		t.Errorf("two starts told the lead %+v, want one note naming b1 and lefthook", got)
	}
}
