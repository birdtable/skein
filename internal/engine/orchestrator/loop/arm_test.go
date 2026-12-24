package loop

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
)

// armHost is a FolderHost whose clones are all there, armed where armed
// says, each read counted by repo.
type armHost struct {
	FolderHost
	armed map[string]bool
	gone  map[string]bool // the repos whose clone is not there
	reads map[string]int
}

func (armHost) Remote(string) (string, bool) { return "", false }

func (h armHost) ArmStep(_ context.Context, repo, main, hooks string) (*workspace.Arm, string) {
	h.reads[repo]++
	if h.armed[repo] {
		return nil, ""
	}
	if h.gone[repo] {
		return &workspace.Arm{Repo: repo, Main: main, Setting: hooks}, "" // as lifecycle.ArmOf: decided once it is cloned
	}
	return &workspace.Arm{Repo: repo, Main: main, Setting: hooks, Folder: "hooks", From: "refs/remotes/origin/main"}, ""
}

type armWords struct{ FolderWords }

func (armWords) ArmLine(a workspace.Arm) string { return a.Repo }

// A round with no start reads each roster repo's main clone at the
// first of its agents the plan names, and arms it again where hatch reads
// it unarmed, as a bump of the pinned hatch on origin's default branch
// leaves it; an armed clone, or a repo whose rearm is false, gets no step,
// and a start's own arm is read once.
//
// What it costs when this fails: every push of a running fleet reads red
// on armed after a bump, until a person arms the clone by hand.
func TestARoundArmsARunningRepoAgainOnAPinChange(t *testing.T) {
	t.Parallel()
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 4\nhome = \"/box\"\n"+
		"[repos.\"acme/off\"]\nrearm = false\n"+
		"[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\nbuilder-1 = { kind = \"builder\", repo = \"acme/hq\" }\n"+
		"builder-2 = { kind = \"builder\", repo = \"acme/shop\" }\nbuilder-3 = { kind = \"builder\", repo = \"acme/off\" }\n"+
		"builder-4 = { kind = \"builder\", repo = \"acme/new\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	h := armHost{armed: map[string]bool{"acme/shop": true}, reads: map[string]int{}}
	c := &Crew{Dirs: paths.Dirs{Home: "/box"}, Roster: f, Host: h, Words: armWords{}, Watching: true}
	leave := func(a string) plan.Action { return plan.Action{Do: plan.Leave, Agent: a} }
	p := &plan.Plan{}
	out := c.arms(t.Context(), []plan.Action{leave("hub"), leave("builder-1"), leave("builder-2"), leave("builder-3"),
		{Do: plan.Start, Agent: "builder-4"}}, p)

	var got []string
	for _, a := range out {
		got = append(got, a.Do+" "+a.Agent)
	}
	want := []string{"arm hub", "leave hub", "leave builder-1", "leave builder-2", "leave builder-3", "arm builder-4", "start builder-4"}
	if len(got) != len(want) {
		t.Fatalf("plan %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("plan %q, want %q", got, want)
		}
	}
	if h.reads["acme/hq"] != 1 || h.reads["acme/shop"] != 1 || h.reads["acme/off"] != 0 || h.reads["acme/new"] != 1 || len(p.Warnings) != 0 {
		t.Errorf("reads %v, warnings %q", h.reads, p.Warnings)
	}
}

// A command's plan, a send's or an up's, reads only the clone of the repo
// it starts in: the worker's rounds rearm the others.
//
// What it costs when this fails: a send to one agent reads every repo's
// main clone, its default branch and its tree, 35 clones and over a
// second on a fleet of 58 agents.
func TestACommandsPlanReadsOnlyTheClonesItStartsIn(t *testing.T) {
	t.Parallel()
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 4\nhome = \"/box\"\n"+
		"[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\nbuilder-1 = { kind = \"builder\", repo = \"acme/shop\" }\n"+
		"builder-2 = { kind = \"builder\", repo = \"acme/new\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	h := armHost{reads: map[string]int{}}
	c := &Crew{Dirs: paths.Dirs{Home: "/box"}, Roster: f, Host: h, Words: armWords{}}
	out := c.arms(t.Context(), []plan.Action{{Do: plan.Leave, Agent: "hub"}, {Do: plan.Leave, Agent: "builder-1"},
		{Do: plan.Start, Agent: "builder-2"}}, &plan.Plan{})
	var got []string
	for _, a := range out {
		got = append(got, a.Do+" "+a.Agent)
	}
	if strings.Join(got, ", ") != "leave hub, leave builder-1, arm builder-2, start builder-2" {
		t.Errorf("plan %q", got)
	}
	if h.reads["acme/hq"] != 0 || h.reads["acme/shop"] != 0 || h.reads["acme/new"] != 1 {
		t.Errorf("a command's plan read the clones %v, want acme/new's alone", h.reads)
	}
}

// A main clone that is not there is armed only where the plan clones it: an
// agent whose own folder is there starts with no clone made, and there is
// nothing to arm.
//
// What it costs when this fails: each start of such an agent fails a step on a
// folder that is not there, and a person reads that the agent didn't start.
func TestACloneNeverMadeIsNotArmed(t *testing.T) {
	t.Parallel()
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 4\nhome = \"/box\"\n"+
		"[agents]\nbuilder-1 = { kind = \"builder\", repo = \"acme/shop\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Crew{Dirs: paths.Dirs{Home: "/box"}, Roster: f, Host: armHost{gone: map[string]bool{"acme/shop": true}, reads: map[string]int{}}, Words: armWords{}}
	main, err := f.CloneDir(c.Dirs, "acme/shop")
	if err != nil {
		t.Fatal(err)
	}
	start := plan.Action{Do: plan.Start, Agent: "builder-1"}
	if out := c.arms(t.Context(), []plan.Action{start}, &plan.Plan{}); len(out) != 1 || out[0].Do != plan.Start {
		t.Errorf("with no clone made or planned the plan is %+v", out)
	}
	cloned := plan.Action{Do: plan.Clone, Agent: "builder-1", Clone: &workspace.Clone{Repo: "acme/shop", Dir: main}}
	if out := c.arms(t.Context(), []plan.Action{cloned, start}, &plan.Plan{}); len(out) != 3 || out[1].Do != plan.Arm {
		t.Errorf("with the clone planned the plan is %+v, want it armed after", out)
	}
}
