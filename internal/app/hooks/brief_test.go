package hooks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Gather reads what lies below the application only through Deps: each
// instruction file's text through ReadFile, said unread when it fails or no
// ReadFile is handed in, each clone's failed fetch through FetchFailed, the
// phase's and the run logs' clone told once, and the run log and NOW line
// through RunLog, for the agent's own team. An agent the roster lacks,
// or a project that did not load, gathers nothing (R9).
//
// What it costs when this fails: a brief that loses its instructions says
// nothing of it, so an agent starts without its card and nobody sees why;
// or a brief reads the disk and git itself again, past the layers.
func TestGatherReadsThroughDeps(t *testing.T) {
	t.Parallel()
	tr, err := rostertree.Load(rostertree.Paths{Roster: fixtures.Roster("acme"), Machine: fixtures.Machine()})
	if err != nil {
		t.Fatal(err)
	}
	p := &Project{Tree: tr}
	d := Deps{Dirs: paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}}

	in, ok := Gather(context.Background(), p, "builder-2", d)
	if !ok || len(in.Instructions) == 0 {
		t.Fatalf("builder-2 gathered %v, %d instructions", ok, len(in.Instructions))
	}
	for _, ins := range in.Instructions {
		if ins.Err != "could not be read" || ins.Text != "" {
			t.Errorf("with no ReadFile, %s reads %q, err %q", ins.Path, ins.Text, ins.Err)
		}
	}
	if len(in.Sync) != 0 || in.Log != "" || in.Now != "" {
		t.Errorf("with no FetchFailed and no RunLog, sync says %q, log %q, now %q", in.Sync, in.Log, in.Now)
	}

	var asked []string
	d.ReadFile = func(path string) ([]byte, error) {
		if strings.HasSuffix(path, "skein.md") {
			return nil, errors.New("permission denied")
		}
		return []byte("the text of " + path), nil
	}
	d.FetchFailed = func(clone string) (string, bool) {
		asked = append(asked, clone)
		return "not synced: " + clone, true
	}
	d.RunLog = func(_ context.Context, _ *formation.Formation, _ formation.Runs, team, agent string) RunLog {
		return RunLog{Where: "acme/hq", Log: "docs/runs/" + team + ".md", Now: "NOW (" + agent + "): on #12"}
	}
	in, _ = Gather(context.Background(), p, "builder-2", d)
	if in.LogWhere != "acme/hq" || in.Log != "docs/runs/shop.md" || in.Now != "NOW (builder-2): on #12" {
		t.Errorf("the run log reads %q in %q, now %q", in.Log, in.LogWhere, in.Now)
	}
	for _, ins := range in.Instructions {
		unread := strings.HasSuffix(ins.File, "skein.md")
		if unread && ins.Err != "could not be read" || !unread && ins.Text != "the text of "+ins.File {
			t.Errorf("%s reads %q, err %q", ins.Path, ins.Text, ins.Err)
		}
	}
	if len(asked) != 1 || len(in.Sync) != 1 || in.Sync[0] != "not synced: "+asked[0] {
		t.Errorf("the phase's and the run logs' one clone: asked %q, sync %q", asked, in.Sync)
	}

	if _, ok := Gather(context.Background(), p, "nobody", d); ok {
		t.Error("an agent the roster lacks gathered a brief")
	}
	if b := Brief(context.Background(), nil, "builder-2", d); b != "" {
		t.Errorf("a project that did not load briefed %q", b)
	}
}

// A start's brief is capped at the roster's [brief] max_chars, and at
// spec.BriefMax where it sets none: long instructions are cut to the cap,
// the cut naming the file a session reads for the rest (#136).
//
// What it costs when this fails: a roster that cuts its brief still starts
// each agent with the whole of it, or one that sets nothing loses part of
// today's brief.
func TestTheBriefIsCappedAtMaxChars(t *testing.T) {
	t.Parallel()
	tr, err := rostertree.Load(rostertree.Paths{Roster: fixtures.Roster("acme"), Machine: fixtures.Machine()})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("Build the shop with care. ", 600)
	d := Deps{Dirs: paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}, ReadFile: func(string) ([]byte, error) { return []byte(long), nil }}
	p := &Project{Tree: tr}
	whole := Brief(context.Background(), p, "builder-2", d)
	if n := utf8.RuneCountInString(whole); n > spec.BriefMax || n < spec.BriefMax-500 {
		t.Errorf("unset: the brief is %d characters, want just under %d", n, spec.BriefMax)
	}
	tr.Formation.Brief = &formation.Brief{MaxChars: 3_000}
	cut := Brief(context.Background(), p, "builder-2", d)
	if n := utf8.RuneCountInString(cut); n > 3_000 || !strings.Contains(cut, "cut:") {
		t.Errorf("max_chars 3000: the brief is %d characters, and names its cut %v:\n%s", n, strings.Contains(cut, "cut:"), cut)
	}
}
