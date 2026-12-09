package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/machine"
)

// withWorkHome gives the test's machine one home besides the default, work,
// and the memory floor when floor is set.
func withWorkHome(t *testing.T, floor bool) string {
	t.Helper()
	work := t.TempDir()
	body := "[accounts]\nhomes = [{ label = \"work\", dir = \"" + work + "\" }]\n"
	if floor {
		body += "\n[memory]\navailable = \"6G\"\n"
		swap(t, &machineInfo, func(string) machine.Info {
			a := int64(6<<30 + 100<<20)
			return machine.Info{Available: &a, Disk: roomyDisk}
		})
	}
	writeFile(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "skein", "machine.toml"), body)
	return work
}

// start --account puts the start on that home and says a command
// chose it; a label that matches no home refuses at once, and an agent may
// not give the flag.
//
// What it costs when this fails: a person's one-off account choice lands on
// the roster's account, or a typo starts an agent somewhere nobody chose.
func TestStartAccountPutsTheStartOnThatHome(t *testing.T) {
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	work := withWorkHome(t, false)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", Account: "ghost"}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "--account ghost") || !strings.Contains(out, "no config home is that account") {
		t.Errorf("an unknown label: exit %d\n%s", code, out)
	}
	t.Setenv("SKEIN_AGENT", "x")
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", Account: "work"}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "--account is a person's to give") {
		t.Errorf("an agent's flag: exit %d\n%s", code, out)
	}
	t.Setenv("SKEIN_AGENT", "")
	if len(p.starts()) != 0 {
		t.Fatalf("a refused start started %v", p.starts())
	}
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", Account: "work"}) }); code != 0 {
		t.Fatalf("start --account work: exit %d\n%s", code, out)
	}
	env := p.fake.Started["builder"].Env
	if env["CLAUDE_CONFIG_DIR"] != work || env["SKEIN_HOME"] != "work" || env["SKEIN_ACCOUNT_BY"] != bound.AccountByCommand {
		t.Errorf("the launch env: %v", env)
	}
	b, err := bound.Read(t.Context(), envDirs(t), "acme", "builder")
	if err == nil && b.AccountBy != "" && b.AccountBy != bound.AccountByCommand {
		t.Errorf("the binding says %q", b.AccountBy)
	}
}

// A start queued under --account keeps it in the queue line, the
// plan's queue line names it, and the start that runs it, a later up's,
// runs on that home with no flag.
//
// What it costs when this fails: waiting for room puts the start back on
// the roster's account, which the person went out of their way to leave.
func TestAQueuedAccountStartKeepsItsAccount(t *testing.T) {
	p := downWithAConversation(t)
	work := withWorkHome(t, true)
	dryRun(t, false)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder", Account: "work"}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "; starts on work: asked for with --account") {
		t.Fatalf("start --account under the floor: exit %d\n%s", code, out)
	}
	if q, ok := heldLine(t); !ok || q.Account != "work" {
		t.Fatalf("the queue line: %+v %v", q, ok)
	}
	if out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); !strings.Contains(out, "starts on work: asked for with --account") {
		t.Errorf("a round under the floor drops it:\n%s", out)
	}
	swap(t, &machineInfo, func(string) machine.Info { a := int64(64 << 30); return machine.Info{Available: &a, Disk: roomyDisk} })
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up with room: exit %d\n%s", code, out)
	}
	if env := p.fake.Started["builder"].Env; env["CLAUDE_CONFIG_DIR"] != work || env["SKEIN_ACCOUNT_BY"] != bound.AccountByCommand {
		t.Errorf("the start that ran the queue line: %v", env)
	}
	if _, ok := heldLine(t); ok {
		t.Error("the hold stands after the start")
	}
	if ls, _, _ := ledger.Read(envDirs(t), "acme"); ledger.AccountAsked(ls, "builder") != "" {
		t.Error("the account is still asked after the start")
	}
}

// up --account plans every agent that starts on it, and an agent that
// runs is left, with the words that say how to move it. While a binding says
// a command chose a home, a roster that says otherwise does not move it.
//
// What it costs when this fails: up --account moves a live agent, or a
// roster edit quietly moves an agent a person put somewhere on purpose.
func TestUpAccountPlansEveryStartOnIt(t *testing.T) {
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 3

[agents]
hub = { kind = "lead", repo = "me/acme" }
builder = { kind = "builder", reports_to = "hub", repo = "me/acme" }
`)
	withWorkHome(t, false)
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) }); code != 0 {
		t.Fatalf("start hub: exit %d\n%s", code, out)
	}
	id, err := readLaunched(envDirs(t), "acme", "hub")
	if err != nil || id == "" {
		t.Fatalf("launched %q: %v", id, err)
	}
	hub := bound.Binding{Schema: bound.Schema, Project: "acme", Agent: "hub", SessionID: id, Source: "startup", Home: "default",
		AccountBy: bound.AccountByRoster, At: time.Now()}
	if err := bound.Write(t.Context(), envDirs(t), hub); err != nil {
		t.Fatal(err)
	}
	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Account: "work"}) })
	if !strings.Contains(out, "runs on default; park it, then start with --account to move it") {
		t.Errorf("the running agent is not left with the words:\n%s", out)
	}
	if !strings.Contains(out, "builder") || !strings.Contains(out, "home work") {
		t.Errorf("builder is not planned on work:\n%s", out)
	}
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Account: "ghost"}) }); code != ending.Code(ending.Refused) {
		t.Errorf("up --account ghost: exit %d\n%s", code, out)
	}

	// a binding a command wrote holds against the roster's pin
	hub.Home, hub.AccountBy = "work", bound.AccountByCommand
	if err := bound.Write(t.Context(), envDirs(t), hub); err != nil {
		t.Fatal(err)
	}
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if !strings.Contains(out, "runs on work (from the command); the roster says auto from its next start after a stop") {
		t.Errorf("the bound agent's plan:\n%s", out)
	}
	// a plain start of a parked agent bound to work keeps the command's home
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Schema: bound.Schema, Project: "acme", Agent: "builder", SessionID: "s1", Source: "startup",
		Home: "work", AccountBy: bound.AccountByCommand, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if out, _ := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); !strings.Contains(out, "home work") {
		t.Errorf("a plain start of an agent bound to work:\n%s", out)
	}
	if out, code := capture(t, func() int { return ConfigShow(envDirs(t), ConfigOptions{File: p.file, Agent: "hub"}) }); code != 0 || !strings.Contains(out, "work (from the command)") {
		t.Errorf("config show: exit %d\n%s", code, out)
	}
}
