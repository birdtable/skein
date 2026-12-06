package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
)

// An agent no live session record speaks for is read from the ledger:
// never started is not started; started and never closed, its tmux server
// gone with a reboot, is stopped unexpectedly and its conversation
// resumed; closed after a stand-down has exited. In the live trial every
// agent of a killed tmux server read as unknown and the plan started each
// fresh, its conversation lost. It fails against the status that
// read nothing for such an agent.
//
// What it costs when this fails: an agent whose tmux died with a reboot reads as never started or as stopped by a person, and its conversation is not resumed.
func TestALostSessionIsStoppedUnexpectedlyAndResumed(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	tr, code := loadTree(envDirs(t), p.file)
	if tr == nil {
		t.Fatal(code)
	}
	f := tr.Formation
	got := func() map[string]string {
		r := statusRead{dirs: envDirs(t)}.report(f, nil)
		out := map[string]string{}
		for _, a := range r.Agents {
			out[a.Name] = a.State
		}
		return out
	}
	if s := got(); s["hub"] != string(contract.NotStarted) || s["builder"] != string(contract.NotStarted) {
		t.Errorf("nothing in the ledger: %v", s)
	}
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "hub", Action: ledger.Started, Reason: "declared, not running"})
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"})
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Closed, Reason: "closed: stood down clean"})
	if s := got(); s["hub"] != string(contract.StoppedUnexpectedly) || s["builder"] != string(contract.Exited) {
		t.Errorf("hub started and never closed, builder closed: %v", s)
	}
	// An adopted session is the conversation the agent's next start
	// resumes: adopt's ledger line reads as a start.
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Adopted, Reason: "adopted session s-9"})
	if s := got(); s["builder"] != string(contract.StoppedUnexpectedly) {
		t.Errorf("an adopted builder: %v", s)
	}
	// The plan resumes hub's conversation: its minted id is in launch.json.
	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein", "acme", "agents", "hub")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "launch.json"), []byte(`{"session":"11111111-1111-4111-8111-111111111111","at":"2026-10-21T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// and its transcript is there: a resume needs one.
	tx := transcript.Path(p.claude, filepath.Join(p.home, "agents", "hub"), "11111111-1111-4111-8111-111111111111")
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tx, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if !strings.Contains(out, "hub") || !strings.Contains(out, "resume: its conversation") {
		t.Errorf("the plan does not resume hub:\n%s", out)
	}
}

// An agent a person's stop holds down reads held by you, as the view says
// it, never paused, which is only ever the project's phase.
//
// What it costs when this fails: status says paused of an agent a person stopped, which only the project's phase is.
func TestStatusSaysAStoppedAgentIsHeldByYou(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	tr, code := loadTree(envDirs(t), p.file)
	if tr == nil {
		t.Fatal(code)
	}
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"})
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Closed, Reason: "closed: stood down clean"})
	path, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.HoldStopped(path, []string{"builder"}, "stop", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, a := range (statusRead{dirs: envDirs(t)}).report(tr.Formation, nil).Agents {
		if want := map[string]contract.State{"hub": contract.NotStarted, "builder": contract.Held}[a.Name]; a.State != string(want) {
			t.Errorf("%s: %s, not %s", a.Name, a.State, want)
		}
	}
}

// An agent started into a folder Claude has not trusted, and that no
// session record speaks for, sits at the trust dialog: it waits on a
// person, with the folder to trust, never stopped unexpectedly. One that
// stood down clean is asked nothing.
//
// What it costs when this fails: a freshly cloned repo nobody trusted holds
// its agent at a dialog all night, and status, the view and the morning
// report say it crashed, so nobody is told to answer it.
func TestAnAgentAtTheTrustDialogWaitsOnYou(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	tr, code := loadTree(envDirs(t), p.file)
	if tr == nil {
		t.Fatal(code)
	}
	var asked []string
	was := untrusted
	t.Cleanup(func() { untrusted = was })
	untrusted = func(_ paths.Dirs, dir string) string {
		asked = append(asked, filepath.Base(dir))
		return "/box/acme/repos/shop"
	}
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "hub", Action: ledger.Started, Reason: "declared, not running"})
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"})
	_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Closed, Reason: "closed: stood down clean"})
	got := map[string]AgentStatus{}
	for _, a := range (statusRead{dirs: envDirs(t)}).report(tr.Formation, nil).Agents {
		got[a.Name] = a
	}
	if h := got["hub"]; h.State != string(contract.WaitingOnYou) || h.Note != "trust this folder: /box/acme/repos/shop" {
		t.Errorf("hub at the dialog: %+v", h)
	}
	if b := got["builder"]; b.State != string(contract.Exited) || len(asked) != 1 || asked[0] != "hub" {
		t.Errorf("builder stood down clean: %+v, asked %v", b, asked)
	}
}

// The trust dialog waits only while its pane's process runs. An
// agent whose process ended at the dialog ("No, exit") is stopped, with
// how it ended and the folder to trust; one whose pane still runs waits on
// a person, as before.
//
// What it costs when this fails: status says "waiting on you" for an agent
// that is gone, while the plan says it would restart it, and the person who
// answers the dialog finds no dialog to answer.
func TestAnAgentThatExitedAtTheTrustDialogIsStopped(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	for _, a := range []string{"hub", "builder"} {
		p.worktree(t, a)
	}
	dryRun(t, false)
	for _, a := range []string{"hub", "builder"} {
		if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: a}) }); code != 0 {
			t.Fatalf("start %s: exit %d\n%s", a, code, out)
		}
	}
	was := untrusted
	t.Cleanup(func() { untrusted = was })
	untrusted = func(paths.Dirs, string) string { return "/box/acme/repos/shop" }
	p.fake.Exit("acme", "builder", 1)
	r, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 {
		t.Fatalf("status: exit %d", code)
	}
	got := map[string]AgentStatus{}
	for _, a := range r.Agents {
		got[a.Name] = a
	}
	if h := got["hub"]; h.State != string(contract.WaitingOnYou) || h.Note != "trust this folder: /box/acme/repos/shop" {
		t.Errorf("hub, its pane at the dialog: %+v", h)
	}
	want := "its process exited 1 before it had a conversation; trust this folder: /box/acme/repos/shop"
	if b := got["builder"]; b.State != string(contract.StoppedUnexpectedly) || b.Note != want {
		t.Errorf("builder, its pane dead: %+v", b)
	}
}

// An agent skein started that sits at the trust dialog when its
// tmux server goes away is stopped, as status says, and the plan and start
// start it again; never "runs outside skein's launcher", which leaves it to
// nobody.
//
// What it costs when this fails: a reboot or a killed server under an agent
// at the dialog leaves it down all night, while the ledger shows skein
// started it.
func TestAnAgentAtTheDialogWhoseServerWentIsRestarted(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	for _, a := range []string{"hub", "builder"} {
		p.worktree(t, a)
	}
	dryRun(t, false)
	for _, a := range []string{"hub", "builder"} {
		if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: a}) }); code != 0 {
			t.Fatalf("start %s: exit %d\n%s", a, code, out)
		}
	}
	swap(t, &untrusted, func(paths.Dirs, string) string { return "/box/acme/repos/shop" })
	p.fake.ServerGone()

	r, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 {
		t.Fatalf("status: exit %d", code)
	}
	for _, a := range r.Agents {
		if a.State != string(contract.StoppedUnexpectedly) {
			t.Errorf("status of %s: %s, %s", a.Name, a.State, a.Note)
		}
	}
	dryRun(t, true)
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if strings.Contains(out, "outside") || strings.Count(out, "stopped unexpectedly") != 2 {
		t.Errorf("the plan does not start both again:\n%s", out)
	}
	out, code = capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 0 || strings.Contains(out, "outside") || !strings.Contains(out, "dry run, nothing started") {
		t.Errorf("start builder: exit %d\n%s", code, out)
	}
}

// start says "is" of an agent that runs, and the plan's reason for
// any other it leaves, never "is runs outside".
//
// What it costs when this fails: start says an agent "is runs outside" or gives no reason for one it leaves.
func TestStartSaysWhyItLeavesAnAgent(t *testing.T) {
	t.Parallel()
	if got := leftLine("builder", "running, idle"); got != "builder is idle" {
		t.Errorf("a running one: %q", got)
	}
	if got := leftLine("builder", "runs outside skein's launcher, idle: left to whoever started it until it ends"); got != "builder: runs outside skein's launcher, idle: left to whoever started it until it ends" {
		t.Errorf("one outside: %q", got)
	}
}

// A pane whose claude runs is never stopped. With no session
// record and no trust hint (a nested repository Claude asks about while
// skein read its parent's trust), the agent is starting for bootGrace,
// then waits at a dialog only a person answers; once its process ends it
// is stopped.
//
// What it costs when this fails: status calls an agent "stopped
// unexpectedly" while its claude sits at a dialog, read after read, and
// nobody is told to answer it.
func TestALivePaneWithNoSessionIsNeverStopped(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	for _, a := range []string{"hub", "builder"} {
		p.worktree(t, a)
	}
	dryRun(t, false)
	for _, a := range []string{"hub", "builder"} {
		if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: a}) }); code != 0 {
			t.Fatalf("start %s: exit %d\n%s", a, code, out)
		}
	}
	swap(t, &untrusted, func(paths.Dirs, string) string { return "" })
	read := func() map[string]AgentStatus {
		t.Helper()
		r, code := ReadStatus(context.Background(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("status: exit %d", code)
		}
		got := map[string]AgentStatus{}
		for _, a := range r.Agents {
			got[a.Name] = a
		}
		return got
	}
	swap(t, &bootGrace, time.Hour)
	for _, a := range read() {
		if a.State != string(contract.Starting) {
			t.Errorf("%s, just started: %+v", a.Name, a)
		}
	}
	swap(t, &bootGrace, 0)
	for _, a := range read() {
		if a.State != string(contract.WaitingOnYou) || a.Note != AtDialog {
			t.Errorf("%s, its pane running past the grace: %+v", a.Name, a)
		}
	}
	p.fake.Exit("acme", "builder", 1)
	if b := read()["builder"]; b.State != string(contract.StoppedUnexpectedly) {
		t.Errorf("builder, its pane dead: %+v", b)
	}
}

// The plan's "to start" is the agents up --apply then starts. up --apply
// lifts a stop's hold before it plans, so the dry run counts a held-down agent
// as a start, and the hint on its line is the command that does start it.
//
// What it costs when this fails: the plan says "0 to start" over two lines that
// each say up --apply starts the agent, and a person reading the count walks
// away from a fleet that is down.
func TestAPlanCountsTheHeldDownAgentsThatUpApplyStarts(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 4), ", reports_to = \"hub\"", "", 1))
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	path, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.HoldStopped(path, []string{"hub", "builder"}, "stop", time.Now()); err != nil {
		t.Fatal(err)
	}
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if !strings.Contains(out, ": 2 to start, 0 queued, 0 left as they are") || strings.Count(out, "skein up --apply starts it again") != 2 {
		t.Fatalf("the dry run's count and its hints disagree:\n%s", out)
	}
	if len(p.starts()) != 0 {
		t.Fatalf("a dry run started %v", p.starts())
	}
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up --apply: exit %d\n%s", code, out)
	}
	if got := p.starts(); len(got) != 2 {
		t.Errorf("up --apply started %v, the plan said 2", got)
	}
}
