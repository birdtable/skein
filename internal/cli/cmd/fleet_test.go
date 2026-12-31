package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	goproc "github.com/birdtable/go-proc/proc"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/observe"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const twoAgents = `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = %d

[agents]
hub = { kind = "lead", repo = "me/acme" }
builder = { kind = "builder", reports_to = "hub", repo = "me/acme" }
`

// a look at the plan and up's dry run both exit 0 and change nothing. The
// same plan applied starts exactly the agents it showed, and a child waits
// for its parent.
//
// What it costs when this fails: a look at the plan starts the fleet, or
// the plan shown is not the plan done.
func TestGoldenPlanChangesNothing(t *testing.T) { //nolint:paralleltest // serial: it sets con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, true)
	out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 {
		t.Fatalf("plan: exit %d\n%s", code, out)
	}
	golden(t, "plan-two-agents.txt", scrub(out, stateRoot(t)...))
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	says(t, "up", out, "would start      hub", "would write", "dry run, nothing started")
	if s := p.starts(); len(s) != 0 {
		t.Fatalf("a dry run started %v", s)
	}
	if l := lines(t); len(l) != 0 {
		t.Fatalf("a dry run logged %v", l)
	}
	if pd, _ := pluginDir(envDirs(t)); exists(pd) {
		t.Fatal("a dry run wrote the plugin")
	}
	if pl, code := keptPlan(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(pl.Actions) != 2 || pl.Actions[1].Do != plan.Wait {
		t.Errorf("its plan: exit %d %+v", code, pl)
	}

	p.worktree(t, "hub")
	p.worktree(t, "builder")
	con.SetDryRun(false)
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || strings.Join(p.starts(), " ") != "hub" || !strings.Contains(out, "1 started, 1 queued") {
		t.Fatalf("apply: exit %d %v\n%s", code, p.starts(), out)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "started hub: declared, not running") || !strings.Contains(got, "queued builder: waits for its parent hub") {
		t.Errorf("log:\n%s", got)
	}
	e, err := startconfig.Started(t.Context(), envDirs(t), "acme", "hub")
	if err != nil || e.Kind != "lead" {
		t.Errorf("no config recorded: %v", err)
	}
	if pd, _ := pluginDir(envDirs(t)); !exists(filepath.Join(pd, "hooks", "hooks.json")) {
		t.Error("the plugin was not written")
	}
	sd, _ := agentState(envDirs(t), "acme", "hub")
	b, err := os.ReadFile(filepath.Join(sd, "settings.json"))
	if err != nil || !strings.Contains(string(b), `"SKEIN_CONFIG": "`+e.Hash+`"`) || !strings.Contains(string(b), `"SKEIN_KIND": "lead"`) ||
		!strings.Contains(string(b), `"SKEIN_CORES": "2"`) {
		t.Errorf("settings: %v\n%s", err, b)
	}
	if s, err := readLaunched(envDirs(t), "acme", "hub"); err != nil || len(s) != 36 {
		t.Errorf("minted id: %q %v", s, err)
	}

	p.session(t, map[string]string{"hub": "idle"})
	out, code = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "would start      builder") || !strings.Contains(out, "leave        hub") {
		t.Errorf("hub at its prompt: exit %d\n%s", code, out)
	}
	_, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	p.session(t, map[string]string{"hub": "idle", "builder": "busy"})
	if out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Errorf("in step: exit %d\n%s", code, out)
	}
}

// T-105, R4 through the commands: above the cap a start is queued with
// the cap and the count, start too; an unreadable launcher
// fails the plan; a missing folder fails the start and logs it.
//
// What it costs when this fails: a start goes ahead above the cap, an unreadable launcher plans as if it were fine, or a missing folder starts and is not logged (R4).
func TestTheGuardsHoldStartsBackAndSayWhy(t *testing.T) {
	p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 1

[agents]
a = { kind = "builder", repo = "me/acme" }
b = { kind = "builder", repo = "me/acme" }
`)
	p.worktree(t, "a")
	dryRun(t, false)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "queued 1st") || !strings.Contains(out, "cap 1 reached (1 running)") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	out, code = capture(t, func() int { return Start(StartOptions{File: p.file, Name: "b"}) })
	if code != 0 || !strings.Contains(out, "b   queued: acme's share of this computer is 1 agent, and 1 is running") {
		t.Errorf("start b: exit %d\n%s", code, out)
	}
	dryRun(t, true)
	const share = "acme's share of this computer is 1 agent, and 1 is running"
	if kept, _ := keptPlan(t, func() int { return Start(StartOptions{File: p.file, Name: "b"}) }); len(kept.Actions) != 1 || kept.Actions[0].Reason != share {
		t.Errorf("start b's dry run: --json's plan is %+v, want the text's reason, %q", kept.Actions, share)
	}
	dryRun(t, false)
	out, code = capture(t, func() int { return Start(StartOptions{File: p.file, Name: "a"}) })
	if code != 0 || !strings.Contains(out, "a   already running, starting.  talk to it: skein agent attach a") {
		t.Errorf("start a, running: exit %d\n%s", code, out)
	}
	p.fake.Fail["listall"] = errors.New("no server")
	out, code = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "could not list what it holds: no server") {
		t.Errorf("unread: exit %d\n%s", code, out)
	}
	for _, c := range []struct {
		o    StartOptions
		code int
		says string
	}{
		{StartOptions{File: p.file, Name: "nobody"}, ending.Code(ending.Usage), "declares no agent called nobody"},
		{StartOptions{File: p.file, Name: "builder"}, ending.Code(ending.Usage), "builder is a kind: skein agent run builder"},
		{StartOptions{File: p.file, Name: "a", Branch: "x"}, ending.Code(ending.Failed), "waits for skein to make worktrees"},
	} {
		if out, code := capture(t, func() int { return Start(c.o) }); code != c.code || !strings.Contains(out, c.says) {
			t.Errorf("%+v: exit %d\n%s", c.o, code, out)
		}
	}
	// no folder and no main clone: the clone is planned first, and with no
	// git login it fails by name, the start held and nothing else run (G-604)
	q := newProject(t, fmt.Sprintf(twoAgents, 3))
	swap(t, &folderReads, lifecycle.Reads(clones{}))
	login := "git clone: fatal: could not read Username for 'https://github.com': terminal prompts disabled"
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{Run: func(context.Context, []string) ([]byte, error) { return nil, errors.New(login) }}))
	dryRun(t, false)
	out, code = capture(t, func() int { return Start(StartOptions{File: q.file, Name: "hub"}) })
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "me/acme was not cloned: "+login) || len(q.starts()) != 0 {
		t.Errorf("no clone and no login: exit %d\n%s", code, out)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "failed hub: clone: "+login) {
		t.Errorf("log: %s", got)
	}
}

// The plan of a fleet, which skein fleet start --dry-run prints, ends on what
// it left undone, as every dry run does, and starts nothing.
//
// What it costs when this fails: a person who previewed a start is left on a
// warning, not told that nothing ran, and the README shows a line skein does
// not print.
func TestAFleetsPlanEndsOnWhatItLeftUndone(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, true)
	out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.HasSuffix(strings.TrimSpace(out), "done       dry run, nothing started") || len(p.starts()) != 0 {
		t.Errorf("the plan: exit %d, %d started, want it to end on what it left undone:\n%s", code, len(p.starts()), out)
	}
}

// The memory guard and the machine cap through the commands: machine.toml's
// [memory] floor holds a start with the reading named, and its cap counts
// another project's sessions.
//
// What it costs when this fails: a start goes ahead below the memory floor without naming the reading, or the machine cap misses another project's sessions (R4).
func TestTheMachineHoldsAStart(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 3))
	mt := filepath.Join(envDirs(t).Config, "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, []byte("cap = 2\n[memory]\navailable = \"6G\"\n"), 0o600)
	swap(t, &MachineInfo, func(string) machine.Info {
		a := int64(6<<30 + 100<<20)
		return machine.Info{Available: &a, Disk: roomyDisk}
	})
	out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "memory: 150 MiB short of the 6G floor") {
		t.Errorf("memory: exit %d\n%s", code, out)
	}
	swap(t, &MachineInfo, func(string) machine.Info { a := int64(60 << 30); return machine.Info{Available: &a, Disk: roomyDisk} })
	p.fake.Hold("tidy", "x")
	p.fake.Hold("tidy", "y")
	out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if !strings.Contains(out, "machine cap 2 reached (tidy 2)") {
		t.Errorf("machine cap:\n%s", out)
	}
}

// T-83 through run: without --wait a throwaway with no room is refused at
// once, refused; with --wait it is queued and expires with its reason
// logged, on a fake clock; with room it starts, named <kind>-<hex>, in a
// folder of its own, reporting to its caller.
//
// What it costs when this fails: a throwaway with no room starts, waits forever, or expires with no reason in the log.
func TestRunQueuesAThrowawayAndExpires(t *testing.T) {
	p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 1

[agents]
hub = { kind = "lead", repo = "me/acme" }
`)
	_ = os.WriteFile(filepath.Join(filepath.Dir(p.file), "kinds-scout.toml"), nil, 0o600)
	p.fake.Hold("acme", "hub")
	dryRun(t, false)
	out, code := capture(t, func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "builder", Task: "list callers"}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "refused: cap 1 reached") {
		t.Fatalf("no wait: exit %d\n%s", code, out)
	}
	// The wait runs in a synctest bubble: plan.WaitFor's floor and the
	// trigger's poll are real timers, and the bubble's clock, which
	// fleetNow reads, passes them at once. capture stays outside, so its
	// goroutine reading the pipe never holds the bubble's clock.
	out, code = capture(t, func() int {
		var code int
		synctest.Test(t, func(t *testing.T) {
			code = Run(t.Context(), RunOptions{File: p.file, Kind: "builder", Task: "list callers", Wait: 30 * time.Minute})
		})
		return code
	})
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "expired: waited 30m0s, cap 1 reached") {
		t.Fatalf("wait: exit %d\n%s", code, out)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "expired builder-") {
		t.Errorf("log: %s", got)
	}
	roster, _ := os.ReadFile(p.file)
	_ = os.WriteFile(p.file, []byte(strings.Replace(string(roster), "cap = 1", "cap = 2", 1)), 0o600)
	p.worktree(t, "hub")
	p.session(t, map[string]string{"hub": "idle"})
	t.Setenv("SKEIN_AGENT", "hub")
	out, code = capture(t, func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "builder", Task: "list callers"}) })
	if code != 0 || !strings.Contains(out, "reporting to hub") {
		t.Fatalf("room: exit %d\n%s", code, out)
	}
	s := p.starts()
	if len(s) != 1 || !instanceName.MatchString(s[0]) {
		t.Errorf("%v", s)
	}
	if in, ok := readInstance(t.Context(), envDirs(t), "acme", s[0]); !ok || in.Parent != "hub" || in.Task != "list callers" {
		t.Errorf("%+v", in)
	}
	for _, c := range []RunOptions{{File: p.file, Kind: "hub"}, {File: p.file, Kind: "nope"}} {
		if _, code := capture(t, func() int { return Run(t.Context(), c) }); code != ending.Code(ending.Usage) {
			t.Errorf("%+v: %d", c, code)
		}
	}
	con.SetDryRun(true)
	if out, code := capture(t, func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "builder"}) }); code != 0 || !strings.Contains(out, "would wait: cap 2 reached (2 running)") {
		t.Errorf("dry, full: %d\n%s", code, out)
	}
}

// settleWait is how long a test's stop waits for a delivered request to
// settle. A stop returns as soon as it settles, so this is only a ceiling:
// at 1 s a machine loaded by the other gates missed it (B-203), and what
// the tests hold is that it settles and what R3 then says, not how fast.
const settleWait = 30 * time.Second

// tellNextRequest plays the session's hook for the next stand-down request
// of agent: a refused request is answered, so each stop asked again writes
// a new one, which the hook tells the session of while the stop waits
// (B-110). It looks for as long as the stop waits.
func tellNextRequest(project, agent string) {
	d, _ := testDirs()                      // folders not read find no request, and the stop times out naming it
	old, _ := marks.Read(d, project, agent) // none is a request with no nonce
	go func() {
		for end := time.Now().Add(settleWait); time.Now().Before(end); {
			if r, err := marks.Read(d, project, agent); err == nil && r.Nonce != old.Nonce {
				marks.Deliver(d, project, agent, r.Session, false)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
}

// T-16 and T-106, the stand-down: a dry run asks nothing and says what the
// tree holds; an undelivered request times out, refused, and stays asked;
// once delivered, a dirty tree or an unpushed commit refuses with what is
// unsaved and Close is never called; a clean, pushed tree is closed, the
// request cleared, each step logged.
//
// What it costs when this fails: a session closed over unsaved work, which
// is the eight commits stranded at the last stand-down (F10).
func TestAStopIsRefusedOverUnsavedWork(t *testing.T) {
	p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	dir := p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	closes := func() int {
		n := 0
		for _, c := range p.fake.Calls {
			if strings.HasPrefix(c, "close") {
				n++
			}
		}
		return n
	}
	dryRun(t, true)
	_ = os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o600)
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder"}) })
	if code != 0 || !strings.Contains(out, "would ask") || !strings.Contains(out, "1 file is changed") {
		t.Fatalf("dry: exit %d\n%s", code, out)
	}
	if _, err := marks.Read(envDirs(t), "acme", "builder"); !errors.Is(err, marks.ErrNone) {
		t.Fatal("a dry run asked")
	}
	con.SetDryRun(false)
	out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: 20 * time.Millisecond}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "not delivered: no hook of that session has read it") || !strings.Contains(out, "session 11111111 (pid "+fmt.Sprint(alive())+")") {
		t.Fatalf("undelivered: exit %d\n%s", code, out)
	}
	holdSaid(t, out, "builder", false)
	r, err := marks.Read(envDirs(t), "acme", "builder")
	if err != nil || r.Session != "11111111-1111-4111-8111-111111111110" {
		t.Fatalf("%+v %v", r, err)
	}
	t.Setenv("SKEIN_FLEET", "acme")
	t.Setenv("SKEIN_AGENT", "builder")
	req, _ := marks.Path(envDirs(t), "acme", "builder")
	swap[io.Reader](t, &hookIn, strings.NewReader(`{"session_id": "`+r.Session+`", "file_path": `+js(req)+`}`))
	var errb strings.Builder
	swap[io.Writer](t, &hookErr, &errb)
	if code := Hook("claude", "FileChanged", ""); code != 2 || !strings.Contains(errb.String(), "stand down now") {
		t.Fatalf("wake: %d %q", code, errb.String())
	}
	t.Setenv("SKEIN_AGENT", "")
	t.Setenv("SKEIN_FLEET", "")
	// G-624: a command chose its home; a refused stop leaves that as it is
	commandBinding(t, r.Session)
	out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "not stopped: 1 file is changed. Nothing was touched.\n") || closes() != 0 {
		t.Fatalf("dirty: exit %d closes %d\n%s", code, closes(), out)
	}
	wantAccountBy(t, bound.AccountByCommand)
	tellNext := func() { tellNextRequest("acme", "builder") }
	git(t, dir, "add", "wip.txt")
	git(t, dir, "-c", "user.email=a@example.com", "-c", "user.name=a", "commit", "-q", "-m", "wip")
	tellNext()
	out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "1 commit isn't pushed") || closes() != 0 {
		t.Fatalf("unpushed: exit %d\n%s", code, out)
	}
	git(t, dir, "push", "-q")
	tellNext()
	out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != 0 || closes() != 1 || !strings.Contains(out, "stood down clean") {
		t.Fatalf("clean: exit %d\n%s", code, out)
	}
	holdSaid(t, out, "builder", true)
	wantAccountBy(t, bound.AccountByRoster)
	if _, err := marks.Read(envDirs(t), "acme", "builder"); !errors.Is(err, marks.ErrNone) {
		t.Error("the request outlived the close")
	}
	got := strings.Join(lines(t), "\n")
	for _, want := range []string{"standdown requested builder", "refused stop builder: refused stop: 1 file is changed", "closed builder: closed: stood down clean"} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q:\n%s", want, got)
		}
	}
	// The closed session's claude has exited: its list no longer has it.
	p.session(t, map[string]string{})
	if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder"}) }); code != 0 || !strings.Contains(out, "not running") {
		t.Errorf("again: %d\n%s", code, out)
	}
	if _, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "nobody"}) }); code != ending.Code(ending.Usage) {
		t.Errorf("nobody: %d", code)
	}
}

// holdSaid is B-330: a stop says what its hold means once its outcome is
// known, in the singular for one agent: stopped when closed, still
// running when refused.
func holdSaid(t *testing.T, out, name string, down bool) {
	t.Helper()
	isDown := strings.Contains(out, name+" stays stopped until skein fleet start\n")
	isUp := strings.Contains(out, name+" is not closed: once it ends, it stays stopped until skein fleet start")
	if isDown != down || isUp == down {
		t.Errorf("%s's hold, down %v:\n%s", name, down, out)
	}
}

// G-152, the order: stop --all closes a lead only once every agent that
// reports to it has ended its stand-down. hub has been told and is idle
// from the start; builder never hears its request, so hub's close waits
// for builder's wait to run out, and builder is refused as stop NAME
// refuses an unsettled one.
//
// What it costs when this fails: a lead closed while its reports are still
// saving their work, with nobody there to answer them.
func TestStopAllClosesALeadAfterItsReports(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	p.fake.Hold("acme", "hub")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"hub": "idle", "builder": "idle"})
	b, _ := os.ReadFile(filepath.Join(p.claude, "fake-agents.json"))
	var list []struct{ SessionID, Name string }
	_ = json.Unmarshal(b, &list)
	for _, s := range list {
		if s.Name != "hub" {
			continue
		}
		// Asked before, and told: stop's own Ask keeps this request (D7).
		if _, err := marks.Ask(t.Context(), envDirs(t), "acme", "hub", marks.Request{Session: s.SessionID, By: "operator", Asked: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if d, _ := marks.Deliver(envDirs(t), "acme", "hub", s.SessionID, false); d != marks.Tell {
			t.Fatal("hub was not told")
		}
	}
	dryRun(t, false)
	wait := 300 * time.Millisecond
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true, Wait: wait}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "1 stood down clean, 1 refused, 0 not running") || !strings.Contains(out, "builder has not settled in 300ms") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	// B-330: the hold is said per outcome: hub down, builder still running
	if !strings.Contains(out, "hub stays stopped until skein fleet start\n") ||
		!strings.Contains(out, "builder is not closed: once it ends") || strings.Contains(out, "builder, hub stay") {
		t.Errorf("the holds:\n%s", out)
	}
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	var closed time.Time
	for _, l := range ls {
		switch {
		case l.Action == ledger.Closed && l.Agent == "hub":
			closed = l.At
		}
	}
	if closed.IsZero() {
		t.Error("hub was not closed after its report's wait")
	}
}

// G-152's refusals: stop takes one of a name, --all or --team, and a team
// the roster has.
//
// What it costs when this fails: stop takes no target, two, or a team the roster does not hold, and stops the wrong agents (R3).
func TestStopTakesANameAllOrATeam(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	for _, o := range []StopOptions{{}, {Name: "hub", All: true}, {Name: "hub", Team: "core"}, {All: true, Team: "core"}, {Team: "nope"}} {
		o.File = p.file
		if _, code := capture(t, func() int { return Stop(o) }); code != ending.Code(ending.Usage) {
			t.Errorf("%+v: exit %d", o, code)
		}
	}
	if len(p.fake.Calls) != 0 {
		t.Errorf("a refused stop called the launcher: %v", p.fake.Calls)
	}
}

// T-108, setup: a dry run writes nothing and says what it would;
// writes the plugin, whose hooks.json is a golden, and the launchd agent,
// and prints no trust step, since a start trusts its folders, and never a git line:
// the clone and an agent's worktree are made by its start (G-604, G-605); a
// second run writes nothing more.
//
// What it costs when this fails: a dry run of setup writes the plugin or the launchd agent (R1), or setup prints a git line it never runs.
func TestSetupWritesThePluginOnlyWithApply(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	bin := skeinIn(t, isolate.TempDir(t))
	swap(t, &skeinPath, func() string { return bin })
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" }) // the installed skein (B-652)
	dryRun(t, true)
	out, code := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	pd, _ := pluginDir(envDirs(t))
	if code != 0 || exists(pd) || !strings.Contains(out, "would write") || strings.Contains(out, "gh repo clone") ||
		strings.Contains(out, "worktree add") || strings.Contains(out, "trust it once") {
		t.Fatalf("dry: exit %d\n%s", code, out)
	}
	con.SetDryRun(false)
	if _, code := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) }); code != 0 {
		t.Fatal(code)
	}
	b, err := os.ReadFile(filepath.Join(pd, "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"FileChanged"`) {
		t.Errorf("hooks.json lacks the wake:\n%s", b)
	}
	if s, _ := os.ReadFile(filepath.Join(pd, "skills", "standdown", "SKILL.md")); !strings.Contains(string(s), "name: standdown") {
		t.Errorf("skill:\n%s", s)
	}
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	_ = os.MkdirAll(filepath.Join(p.home, "repos", "me", "acme", ".git"), 0o700)
	out, _ = capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	if strings.Contains(out, "write      "+pd) || strings.Contains(out, "gh repo clone") || strings.Contains(out, "worktree add") {
		t.Errorf("a second setup:\n%s", out)
	}
}

// setup and the trust dialog: a start marks the folders it starts in trusted
// (R6), so setup asks a person for no trust step; a roster with
// trust_folders = false trusts nothing, so setup names the clone to trust
// once, a step for the person, and ends on it.
//
// What it costs when this fails: setup tells a person to accept a dialog skein accepts itself, or a roster that turned trust off is never told to trust its clone.
func TestSetupNamesTheTrustStepOnlyWithTrustFoldersOff(t *testing.T) { //nolint:paralleltest // serial: it swaps skeinPath, installedSkein and con.DryRun()
	for _, off := range []bool{false, true} {
		roster := fmt.Sprintf(twoAgents, 2)
		if off {
			roster = strings.Replace(roster, "cap = 2\n", "cap = 2\ntrust_folders = false\n", 1)
		}
		p := newProject(t, roster)
		bin := skeinIn(t, isolate.TempDir(t))
		swap(t, &skeinPath, func() string { return bin })
		swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" })
		dryRun(t, true)
		out, code := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
		clone := filepath.Join(p.home, "repos", "me", "acme")
		want := "trust it once: claude in " + clone + ", accept the dialog, then /exit"
		if got := strings.Count(out, "trust it once"); code != 0 || (off && (got != 1 || !strings.Contains(out, want))) || (!off && got != 0) {
			t.Errorf("trust_folders off=%v: exit %d, %d trust step(s), want %v once:\n%s", off, code, got, off, out)
		}
	}
}

// G-142, setup and add_dirs: each missing folder is one step however many
// agents name it. A main clone, by a home-relative or an absolute path, is
// no step, since the start that adds it clones it (G-604), and has no
// trust line; anything else is a folder to make, and check warns for each.
// A folder that is there gives no step and no warning.
//
// What it costs when this fails: setup repeats a missing folder once per agent, or asks a person to make a folder the start would clone (G-604).
func TestSetupSaysHowToMakeEveryAddDir(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), "[agents]", "[defaults]\nadd_dirs = [\"repos/me/docs\"]\n\n[agents]", 1))
	dir := filepath.Dir(p.file)
	notes, there := filepath.Join(dir, "notes"), filepath.Join(dir, "there")
	_ = os.MkdirAll(filepath.Join(dir, "agents"), 0o700)
	_ = os.MkdirAll(there, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "agents", "builder.toml"),
		[]byte(fmt.Sprintf("add_dirs = [%q, %q, %q, %q]\n", "repos/me/docs", filepath.Join(p.home, "repos", "me", "acme"), notes, there)), 0o600)
	bin := skeinIn(t, isolate.TempDir(t))
	swap(t, &skeinPath, func() string { return bin })
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" }) // the installed skein (B-652)
	dryRun(t, true)
	out, code := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	docs := filepath.Join(p.home, "repos", "me", "docs")
	if want := "make " + notes + " (add_dirs of builder)"; code != 0 || strings.Count(out, want) != 1 {
		t.Errorf("setup lacks %q once: exit %d\n%s", want, code, out)
	}
	if strings.Contains(out, "gh repo clone") || strings.Contains(out, "trust it once") || strings.Contains(out, there) {
		t.Errorf("a clone twice, trust for an added folder, or a step for one that is there:\n%s", out)
	}
	out, _ = capture(t, func() int { return Check(p.file) })
	for _, want := range []string{"add_dirs " + docs + " of hub, builder is not there", "add_dirs " + notes + " of builder is not there"} {
		if !strings.Contains(out, want) {
			t.Errorf("check lacks %q:\n%s", want, out)
		}
	}
	for _, d := range []string{filepath.Join(docs, ".git"), filepath.Join(p.home, "repos", "me", "acme", ".git"), notes} {
		_ = os.MkdirAll(d, 0o700)
	}
	if out, _ := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) }); strings.Contains(out, "add_dirs") {
		t.Errorf("setup, every folder there:\n%s", out)
	}
	if out, _ := capture(t, func() int { return Check(p.file) }); strings.Contains(out, "add_dirs") {
		t.Errorf("check, every folder there:\n%s", out)
	}
}

// T-109, skein job: it runs the command holding a slot and exits with its
// status, lists who holds what, refuses a job machine.toml does not name,
// and and a bad machine.toml is a config error.
//
// What it costs when this fails: skein job runs two heavy jobs at once, loses a command's exit status, or runs a job machine.toml does not name.
func TestJobHoldsASlotAndItsHookNamesTheWrapper(t *testing.T) {
	newProject(t, fmt.Sprintf(twoAgents, 1))
	mt := machineFile(t)
	out, _ := capture(t, func() int { return Job(envDirs(t), JobOptions{}) })
	if !strings.Contains(out, "no [jobs]") {
		t.Errorf("no jobs:\n%s", out)
	}
	_ = os.WriteFile(mt, []byte("[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test *)\"]\n\n[jobs.check]\nslots = 2\nfirst = [\"hub\"]\n"), 0o600)
	if code := Job(envDirs(t), JobOptions{Name: "heavy-test", Argv: []string{"sh", "-c", "exit 3"}}); code != 3 {
		t.Errorf("exit %d", code)
	}
	// B-657: each job is headed by its own turn, from its own first
	out, code := capture(t, func() int { return Job(envDirs(t), JobOptions{}) })
	if code != 0 || !strings.Contains(out, "heavy-test: 1 of 1 slots free, 0 waiting; in turn: e2e first, from any fleet; then whoever asked first, across every fleet") ||
		!strings.Contains(out, "check: 2 of 2 slots free, 0 waiting; in turn: hub first, from any fleet; then whoever asked first, across every fleet") {
		t.Errorf("list: %d\n%s", code, out)
	}
	if out, _ := capture(t, func() int { return Job(envDirs(t), JobOptions{JSON: true}) }); !strings.Contains(out, `"free": 1`) {
		t.Errorf("json:\n%s", out)
	}
	for _, o := range []JobOptions{{Name: "nope", Argv: []string{"true"}}, {Name: "heavy-test"}} {
		if _, code := capture(t, func() int { return Job(envDirs(t), o) }); code != ending.Code(ending.Usage) {
			t.Errorf("%+v: %d", o, code)
		}
	}
	_ = os.WriteFile(mt, []byte("[jobs.x]\nslots = 0\n"), 0o600)
	if _, code := capture(t, func() int { return Job(envDirs(t), JobOptions{}) }); code != ending.Code(ending.NotReady) {
		t.Errorf("a bad machine.toml: %d", code)
	}
}

// T-82 through the Engine's worker: a round at once, then one when
// the ledger changes, each logged as a watch line with its trigger, until
// the context ends.
//
// What it costs when this fails: the watch misses a change to the ledger.
func TestAWatchRunsUntilInterrupted(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	dryRun(t, false)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	// A round is waited for until it is logged, as long as a loaded box takes;
	// the deadline is only the backstop that ends a watch that never ran (#242).
	waitLog := func(n int) bool {
		backstop := time.Now().Add(2 * time.Minute)
		for time.Now().Before(backstop) {
			c := 0
			for _, l := range lines(t) {
				if strings.HasPrefix(l, "watch ") {
					c++
				}
			}
			if c >= n {
				return true
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Errorf("fewer than %d rounds within the backstop: %v", n, lines(t))
		return false
	}
	out, code := capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int)
		go func() { done <- watchFleet(ctx, fl) }()
		if waitLog(1) {
			_ = ledger.Append(envDirs(t), ledger.Line{Project: "acme", Action: ledger.Closed, Agent: "x", Reason: "closed: stood down clean"})
			waitLog(2)
		}
		cancel()
		return <-done
	})
	if code != 0 {
		t.Errorf("exit %d\n%s", code, out)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "watch : changed: the history") {
		t.Errorf("%s", got)
	}
}

// B-103, the Lifecycle's resume: team and remove start a stood-down agent
// on its binding's conversation only when its transcript is there, and
// fresh when its claude never had a turn.
//
// What it costs when this fails: team or remove resumes a conversation with no transcript, or starts fresh over one that exists (B-103).
func TestTheLifecycleResumesOnlyAConversationThatExists(t *testing.T) {
	const id = "5ccf4a28-1111-4111-8111-111111111111"
	for _, had := range []bool{false, true} {
		p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
		wt := p.worktree(t, "builder")
		dryRun(t, false)
		if had {
			tx := transcript.Path(p.claude, wt, id)
			_ = os.MkdirAll(filepath.Dir(tx), 0o700)
			_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
		}
		tr, err := rostertree.Load(rostertree.Paths{Roster: p.file})
		if err != nil {
			t.Fatal(err)
		}
		a, _ := tr.Formation.Agent("builder")
		tg := target(t.Context(), envDirs(t), tr.Formation, a)
		tg.Session = id
		if err := writeLaunched(t.Context(), envDirs(t), "acme", "builder", id); err != nil {
			t.Fatal(err)
		}
		_, _ = capture(t, func() int {
			if err := (machineLife{}).Start(context.Background(), tg, true); err != nil {
				t.Error(err)
			}
			return 0
		})
		want := "started builder: declared, not running; fresh: its session " + short(id) + " has no transcript to resume"
		if had {
			// a binding written with no account, on a home the switcher
			// rewrites, resumes and says which side it could not read (#341)
			want = "resumed builder: declared, not running; resume: its conversation, session " + short(id) + "; the account it ran on is unread"
		}
		// the restart places its start, so it trusts the folder first (B-653),
		// and the scratch it adds, which is in no repository
		scratch, _ := envDirs(t).Scratch("acme", "builder")
		if got := strings.Join(lines(t), "\n"); got != want+"; trusted "+realOf(t, tg.Dir)+" first; trusted "+realOf(t, scratch)+" first" {
			t.Errorf("transcript %v: %s", had, got)
		}
		if l, _ := readLaunched(envDirs(t), "acme", "builder"); (l == id) != had {
			t.Errorf("transcript %v: launched %s", had, l)
		}
	}
}

// The Lifecycle remove and team call: a start through the guards, refused
// while the agent runs; a stand-down through stop's whole path, closing a
// clean session once its hook has been told.
//
// What it costs when this fails: team or remove starts an agent past the guards or while it runs, or closes a session whose hook was never told.
func TestTheMachinesLifecycleStartsAndStandsDown(t *testing.T) {
	p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	p.worktree(t, "builder")
	dryRun(t, false)
	tr, err := rostertree.Load(rostertree.Paths{Roster: p.file})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := tr.Formation.Agent("builder")
	tg := target(t.Context(), envDirs(t), tr.Formation, a)
	if _, code := capture(t, func() int {
		if err := (machineLife{}).Start(context.Background(), tg, true); err != nil {
			t.Error(err)
		}
		return 0
	}); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("start: %v", p.fake.Calls)
	}
	p.session(t, map[string]string{"builder": "idle"})
	_, _ = capture(t, func() int {
		if err := (machineLife{}).Start(context.Background(), tg, false); err == nil || !strings.Contains(err.Error(), "running") {
			t.Errorf("a second start: %v", err)
		}
		return 0
	})
	go func() {
		for range 400 {
			if r, err := marks.Read(envDirs(t), "acme", "builder"); err == nil {
				marks.Deliver(envDirs(t), "acme", "builder", r.Session, false)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	_, _ = capture(t, func() int {
		if err := (machineLife{}).StandDown(context.Background(), tg); err != nil {
			t.Errorf("stand down: %v", err)
		}
		return 0
	})
	if !strings.Contains(strings.Join(p.fake.Calls, ";"), "close builder") {
		t.Errorf("%v", p.fake.Calls)
	}
}

// The Stop hook keeps a busy session going once per request, and never
// while it is already continuing for a stop hook.
//
// What it costs when this fails: a busy session is released before its stand-down, or held in a loop by its own stop hook.
func TestTheStopHookBlocksOnce(t *testing.T) {
	newProject(t, fmt.Sprintf(twoAgents, 1))
	r, _ := marks.Ask(t.Context(), envDirs(t), "acme", "builder", marks.Request{Session: "s-1", By: "operator", Asked: time.Now()})
	t.Setenv("SKEIN_FLEET", "acme")
	t.Setenv("SKEIN_AGENT", "builder")
	var b strings.Builder
	swap[io.Writer](t, &briefOut, &b)
	for _, in := range []string{`{"session_id": "s-1", "stop_hook_active": true}`, `{"session_id": "s-1"}`, `{"session_id": "s-1"}`} {
		swap[io.Reader](t, &hookIn, strings.NewReader(in))
		if code := Hook("claude", "Stop", ""); code != 0 {
			t.Errorf("exit %d", code)
		}
	}
	if strings.Count(b.String(), `"decision":"block"`) != 1 || !marks.Delivered(envDirs(t), "acme", "builder", r) {
		t.Errorf("%s", b.String())
	}
}

// hidden is a launcher that cannot list other fleets' sessions.
type hidden struct{ spec.Launcher }

// The strict MCP set from mcp.json, a roster's [phase] refusing every start
// it cannot read (R4), a crashed pane resumed on its own conversation, a
// dead pane closed by stop, and a machine cap a launcher cannot count.
//
// What it costs when this fails: an agent sees MCP servers the roster did not name, a start goes ahead on a phase it cannot read (R4), or a crashed pane loses its conversation.
func TestTheLaunchCarriesTheMCPSetAndACrashResumes(t *testing.T) {
	p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

# its three starts go down within a second: the restart bound's gap is not
# what this test is about
[sweep]
restart_gap = "1ns"

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	dir := filepath.Dir(p.file)
	_ = os.MkdirAll(filepath.Join(dir, "kinds"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "kinds", "builder.toml"), []byte("mcp = [\"github\"]\n"), 0o600)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "mcp [github]: no definition in mcp.json") {
		t.Fatalf("no definition: exit %d\n%s", code, out)
	}
	_ = os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(`{"mcpServers": {"github": {"command": "gh-mcp"}}}`), 0o600)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("defined: exit %d\n%s", code, out)
	}
	sd, _ := agentState(envDirs(t), "acme", "builder")
	if b, _ := os.ReadFile(filepath.Join(sd, "mcp.json")); !strings.Contains(string(b), "gh-mcp") {
		t.Errorf("mcp.json:\n%s", b)
	}
	// B-103: a claude that exited before its first turn left no transcript,
	// and --resume of its id would exit 1 every round.
	first, _ := readLaunched(envDirs(t), "acme", "builder")
	p.fake.Exit("acme", "builder", 1)
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "its process exited 1, and fake kept its session: closes the session; fresh: its session ") {
		t.Fatalf("no conversation: exit %d\n%s", code, out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	if id == first || id == "" {
		t.Errorf("started fresh on %q, was %q", id, first)
	}
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
	p.fake.Exit("acme", "builder", 137)
	// G-353: the restart says what the launcher that wrote the handle keeps, in its own word
	p.fake.Caps.Kept = "pane"
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "its process exited 137, and fake kept its pane: closes the pane; resume: its conversation") {
		t.Fatalf("crash: exit %d\n%s", code, out)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "resumed builder") {
		t.Errorf("not resumed:\n%s", got)
	}
	if id2, _ := readLaunched(envDirs(t), "acme", "builder"); id2 != id {
		t.Errorf("resumed %s, was %s", id2, id)
	}
	p.fake.Exit("acme", "builder", 0)
	if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder"}) }); code != 0 || !strings.Contains(out, "builder's pane is closed") {
		t.Errorf("a dead pane's stop: exit %d\n%s", code, out)
	}
	// G-200: the stop holds it down until up releases it
	if out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); !strings.Contains(out, "stopped by skein agent stop at") {
		t.Errorf("a stopped agent is not held:\n%s", out)
	}
	held := holdsOf(envDirs(t), "acme")
	if out, err := held.ReleaseStopped(t.Context(), nil); err != nil || len(out) != 1 {
		t.Fatalf("release: %v %v", out, err)
	}
	mt := filepath.Join(envDirs(t).Config, "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, []byte("cap = 4\n"), 0o600)
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return hidden{p.fake}, nil })
	if out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); !strings.Contains(out, "cannot list other fleets' sessions") {
		t.Errorf("machine count:\n%s", out)
	}
	roster, _ := os.ReadFile(p.file)
	_ = os.WriteFile(p.file, append(roster, []byte("\n[phase]\nrepo = \"me/fleet\"\nfile = \"phase.json\"\n\n[states.paused]\nroles = [\"lead\"]\n\n[states.building]\nroles = [\"*\"]\n")...), 0o600)
	swap(t, &phaseSource, func(paths.Dirs, *domainroster.Formation) (observe.PhaseSource, error) {
		return &observe.FakePhase{Err: errors.New("404")}, nil
	})
	if out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || !strings.Contains(out, "the phase could not be read") {
		t.Errorf("phase unread: exit %d\n%s", code, out)
	}
	swap(t, &phaseSource, func(paths.Dirs, *domainroster.Formation) (observe.PhaseSource, error) {
		return &observe.FakePhase{Body: []byte(`{"phase": "paused", "decision": "ruling 12"}`)}, nil
	})
	if out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || !strings.Contains(out, "phase paused (ruling 12) allows no builder") {
		t.Errorf("phase paused: exit %d\n%s", code, out)
	}
	// Plan read paused and cached it. With the remote unread, plan falls back to that
	// young cache, and its hold says the phase is a cached one, with its age.
	swap(t, &phaseSource, func(paths.Dirs, *domainroster.Formation) (observe.PhaseSource, error) {
		return &observe.FakePhase{Err: errors.New("timeout")}, nil
	})
	if out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); !strings.Contains(out, "phase paused (ruling 12), as cached under a minute ago, allows no builder") {
		t.Errorf("a hold on a cached phase does not say it is cached:\n%s", out)
	}
	// The remote flips to building while the paused cache is young: plan reads the source
	// first, so the builder is no longer held by the phase.
	swap(t, &phaseSource, func(paths.Dirs, *domainroster.Formation) (observe.PhaseSource, error) {
		return &observe.FakePhase{Body: []byte(`{"phase": "building", "decision": "ruling 13"}`)}, nil
	})
	if out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }); strings.Contains(out, "allows no builder") {
		t.Errorf("plan held the builder on the paused phase it cached, past the remote's building:\n%s", out)
	}
}

// What the fleet commands refuse, each with its code: a launcher skein
// does not know, a throwaway whose kind wants a worktree skein does not
// make, --branch, and a stop of a session nothing can name.
//
// What it costs when this fails: a fleet command accepts an unknown launcher, a worktree kind skein cannot make, or a stop of a session nothing names, with the wrong exit code.
func TestTheFleetCommandsRefuseWhatTheyCannotDo(t *testing.T) {
	p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 3

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	dir := filepath.Dir(p.file)
	_ = os.MkdirAll(filepath.Join(dir, "kinds"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "kinds", "scout.toml"), []byte("worktree = true\n"), 0o600)
	dryRun(t, false)
	if out, code := capture(t, func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "scout"}) }); code != ending.Code(ending.Failed) || !strings.Contains(out, "does not make an instance's worktree") {
		t.Errorf("worktree kind: exit %d\n%s", code, out)
	}
	if _, code := capture(t, func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "scout", Branch: "x"}) }); code != ending.Code(ending.Failed) {
		t.Errorf("--branch: %d", code)
	}
	p.fake.Hold("acme", "builder")
	if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder"}) }); code != ending.Code(ending.Failed) || !strings.Contains(out, "no session id is known") {
		t.Errorf("no session: exit %d\n%s", code, out)
	}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) {
		return nil, fmt.Errorf("the launcher %q: %w", "screen", spec.ErrNotRegistered)
	})
	for name, f := range map[string]func() int{
		"plan": func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) },
		"stop": func() int { return Stop(StopOptions{File: p.file, Name: "builder"}) },
		"run":  func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "scout"}) },
	} {
		if out, code := capture(t, f); code != ending.Code(ending.Failed) || !strings.Contains(out, `the launcher "screen": not registered`) {
			t.Errorf("%s: exit %d\n%s", name, code, out)
		}
	}
	// no variable names the data folder, so it is the one each system has under the home it reads
	t.Setenv(isolate.FolderVars().Data, "")
	home := isolate.TempDir(t)
	isolate.Home(t, home)
	d, err := pluginDir(envDirs(t))
	if rel, relErr := filepath.Rel(home, d); err != nil || relErr != nil || !filepath.IsLocal(rel) || !strings.HasSuffix(d, filepath.Join("skein", "plugins", "claude")) {
		t.Errorf("plugin dir %s, want skein's own under %s: %v", d, home, err)
	}
	if ordinal(2)+ordinal(3)+ordinal(11)+ordinal(22) != "2nd3rd11th22nd" || parentOr("") != "the operator" {
		t.Error("words")
	}
}

// An add_dirs entry reaches --add-dir as setup and check read it: ~/ is the
// person's home and a relative entry is under the project's home, never the
// worktree (B-224).
//
// What it costs when this fails: setup clones repos/me/docs under home, and
// the agent's claude is handed repos/me/docs, read from its worktree, or a
// literal ~ it cannot open.
func TestAnAddDirReachesTheLaunchResolved(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), "[agents]", "[defaults]\nadd_dirs = [\"repos/me/docs\", \"~/notes\"]\n\n[agents]", 1))
	person := t.TempDir()
	isolate.Home(t, person)
	p.worktree(t, "hub")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	argv := strings.Join(p.fake.Started["hub"].Argv, " ")
	for _, want := range []string{"--add-dir " + filepath.Join(p.home, "repos", "me", "docs"), "--add-dir " + filepath.Join(person, "notes")} {
		if !strings.Contains(argv, want) {
			t.Errorf("the launch lacks %q:\n%s", want, argv)
		}
	}
	if strings.Contains(argv, "~") || strings.Contains(argv, "--add-dir repos/") {
		t.Errorf("an add_dirs entry reached the launch as written:\n%s", argv)
	}
}

// G-450. cross_session_inbound reaches the --settings file a start passes
// as Claude's crossSessionInbound, and unset writes no key, so Claude's
// own per-message default decides.
//
// What it costs when this fails: a team set to accept its hub's messages
// starts without it, and every message from the hub waits on a dialog.
func TestCrossSessionInboundReachesTheSettingsFile(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"cross_session_inbound = \"accept\"\n", `"crossSessionInbound": "accept"`},
		{"cross_session_inbound = \"refuse\"\n", `"crossSessionInbound": "refuse"`},
		{"", ""},
	} {
		roster := fmt.Sprintf(twoAgents, 2)
		if tc.line != "" {
			roster = strings.Replace(roster, "[agents]", "[runtime.claude]\n"+tc.line+"\n[agents]", 1)
		}
		p := newProject(t, roster)
		p.worktree(t, "hub")
		dryRun(t, false)
		if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
			t.Fatalf("up: exit %d\n%s", code, out)
		}
		sd, _ := agentState(envDirs(t), "acme", "hub")
		b, err := os.ReadFile(filepath.Join(sd, "settings.json"))
		switch {
		case err != nil:
			t.Fatal(err)
		case tc.want != "" && !strings.Contains(string(b), tc.want):
			t.Errorf("%q: settings:\n%s", tc.line, b)
		case tc.want == "" && strings.Contains(string(b), "crossSessionInbound"):
			t.Errorf("unset wrote the key:\n%s", b)
		}
	}
}

// B-502. An agent in bypassPermissions starts with it on the launch line and
// keeps everything of skein's that holds in that mode: the settings file's
// deny rules, and skein's plugin, whose PreToolUse guards on Bash (the
// phase gate) and AskUserQuestion (the ask guard) fail closed. plan and
// doctor say plainly that it runs in bypass, and up starts it.
//
// What it costs when this fails: an agent with no prompts also loses the
// gate and the guard, the two things left between it and a push the phase
// holds or a question nobody is awake for.
func TestAnAgentInBypassKeepsSkeinsGuards(t *testing.T) {
	roster := strings.Replace(fmt.Sprintf(twoAgents, 2), "[agents]", "[defaults]\ndeny = [\"Bash(git push --force*)\"]\n\n[runtime.claude]\npermission_mode = \"bypassPermissions\"\n\n[agents]", 1)
	p := newProject(t, roster)
	p.worktree(t, "hub")
	out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "would start      hub") || !strings.Contains(out, "hub runs in bypassPermissions: no permission prompts") || strings.Contains(out, "refused") {
		t.Fatalf("plan: exit %d\n%s", code, out)
	}
	if out, _ := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) }); !strings.Contains(out, "hub runs in bypassPermissions: no permission prompts") {
		t.Errorf("doctor:\n%s", out)
	}
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || strings.Join(p.starts(), " ") != "hub" {
		t.Fatalf("up: exit %d %v\n%s", code, p.starts(), out)
	}
	pd, _ := pluginDir(envDirs(t))
	line := strings.Join(p.fake.Started["hub"].Argv, " ")
	if !strings.Contains(line, "--permission-mode bypassPermissions") || !strings.Contains(line, "--plugin-dir "+pd) || !strings.Contains(line, "--settings ") {
		t.Errorf("launch line: %s", line)
	}
	sd, _ := agentState(envDirs(t), "acme", "hub")
	b, err := os.ReadFile(filepath.Join(sd, "settings.json"))
	if err != nil || !strings.Contains(string(b), `"Bash(git push --force*)"`) {
		t.Errorf("settings: %v\n%s", err, b)
	}
	b, err = os.ReadFile(filepath.Join(pd, "hooks", "hooks.json"))
	var h struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Args      []string `json:"args"`
				OnFailure string   `json:"onFailure"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err != nil || json.Unmarshal(b, &h) != nil {
		t.Fatalf("hooks.json: %v\n%s", err, b)
	}
	guards := map[string]string{}
	for _, g := range h.Hooks["PreToolUse"] {
		for _, c := range g.Hooks {
			if c.OnFailure == "block" && len(c.Args) > 0 {
				guards[c.Args[len(c.Args)-1]] = g.Matcher
			}
		}
	}
	if guards["gate"] != "Bash|Monitor|PowerShell" || guards["ask"] != "AskUserQuestion" {
		t.Errorf("the guards in the plugin a bypass agent runs with: %v", guards)
	}
}

// B-460, through the commands: the hub was adopted, and Claude's list has
// no session of it (its registry entry could not be read once the disk
// filled), so the ledger alone reads it stopped unexpectedly. While the
// process its binding names runs, up leaves it and says why; once that
// process has ended, up still leaves it, since it belongs to whoever
// adopted it, and only skein agent start hub starts it again.
//
// What it costs when this fails: the watch resumes the operator's live hub
// conversation in a second process.
func TestUpNeverResumesAnAdoptedHub(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, true)
	pid := 4242
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "hub", SessionID: "8e849c56-0000-4000-8000-000000000000",
		PID: &pid, PIDStart: "Tue Oct 21 09:00:00 2026", Source: SourceAdopt, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "hub", Action: ledger.Adopted, Reason: "adopted session 8e849c56"}); err != nil {
		t.Fatal(err)
	}
	up := func() map[string]plan.Action {
		t.Helper()
		pl, code := keptPlan(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		if code != 0 {
			t.Fatalf("up: exit %d\n%+v", code, pl)
		}
		by := map[string]plan.Action{}
		for _, a := range pl.Actions {
			by[a.Agent] = a
		}
		return by
	}
	swap(t, &proc.StartOf, func(n int) (string, error) {
		if n == pid {
			return "Tue Oct 21 09:00:00 2026", nil
		}
		return "", proc.ErrGone
	})
	if a := up()["hub"]; a.Do != plan.Leave || !strings.Contains(a.Reason, "may still run as pid 4242") {
		t.Errorf("the adopted hub's process runs: %+v", a)
	}
	proc.StartOf = func(int) (string, error) { return "", proc.ErrGone }
	if a := up()["hub"]; a.Do != plan.Leave || !strings.Contains(a.Reason, "imported") {
		t.Errorf("the adopted hub's process ended: %+v", a)
	}
	if pl, _ := keptPlan(t, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) }); len(pl.Actions) == 0 || !strings.HasPrefix(pl.Actions[0].Reason, "imported, not running; fresh: its session ") {
		t.Errorf("skein agent start hub does not start it:\n%+v", pl)
	}
}

// B-465: an adopted hub whose person ended it (/exit) has no record left,
// and the ledger alone read it stopped unexpectedly, though it was theirs
// to end. status says what the plan does: exited, adopted, not running,
// left to whoever adopted it. A builder skein started that ended the same
// way still reads stopped unexpectedly.
//
// What it costs when this fails: status shows the operator's own /exit as
// a crash, and the view paints it red.
func TestStatusReadsAnEndedAdoptedHubAsItsPersons(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	pid := 4242
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "hub", SessionID: "8e849c56-0000-4000-8000-000000000000",
		PID: &pid, PIDStart: "Tue Oct 21 09:00:00 2026", Source: SourceAdopt, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, l := range []ledger.Line{{Project: "acme", Agent: "hub", Action: ledger.Adopted, Reason: "adopted session 8e849c56"},
		{Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"}} {
		if err := ledger.Append(envDirs(t), l); err != nil {
			t.Fatal(err)
		}
	}
	swap(t, &proc.StartOf, func(int) (string, error) { return "", proc.ErrGone })
	paneRounds(t, envDirs(t), p.file)()
	out, code := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file, JSON: true}) })
	var r StatusReport
	if code != 0 || json.Unmarshal([]byte(out), &r) != nil {
		t.Fatalf("status: exit %d\n%s", code, out)
	}
	for _, a := range r.Agents {
		switch {
		case a.Name == "hub" && (a.State != string(contract.Exited) || a.Note != plan.AdoptedDown):
			t.Errorf("the ended adopted hub: %s, %q", a.State, a.Note)
		case a.Name == "builder" && a.State != string(contract.StoppedUnexpectedly):
			t.Errorf("the builder skein started: %s", a.State)
		}
	}
}

// A run that queued starts ends on "stopped at" with the line that starts
// them as room frees, never on "needs you": a guard's limit holds them,
// and no one lifts it by answering.
//
// What it costs when this fails: every up the cap holds asks the operator
// for something they cannot do.
func TestAQueuedStartIsNoNeed(t *testing.T) {
	e := heldEnding(2, 1)
	if e.Word() != "stopped at" || !strings.Contains(e.What(), "1 queued") {
		t.Errorf("%q %q", e.Word(), e.What())
	}
}

const twoTops = `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = %d

[agents]
hub  = { kind = "lead", repo = "me/acme" }
solo = { kind = "builder", repo = "me/acme" }
`

// #140, from a fleet's night run, and #149: a watch reads skein.toml again
// each round, and the file's change is a round of its own, so a cap raised
// while it runs starts what it queued with nothing else happening; a roster
// that no longer reads leaves it on the last one that did, and says why.
//
// What it costs when this fails: the watch queues starts against the cap it
// started with, all night, while a start by hand passes the cap the file
// says, and its rounds read "cap 6 reached (9 running)".
func TestAWatchReadsTheRosterEachRound(t *testing.T) {
	swap(t, &watchGap, 100*time.Millisecond) // its three rounds, not 10 s of gaps
	p := newProject(t, fmt.Sprintf(twoTops, 1))
	p.worktree(t, "hub")
	p.worktree(t, "solo")
	roster, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	has := func(want string) bool {
		for range 4000 { // a loaded box takes seconds over a round
			if strings.Contains(strings.Join(lines(t), "\n"), want) {
				return true
			}
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}
	capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int)
		go func() { done <- watchFleet(ctx, fl) }()
		if !has("queued solo: cap 1 reached") {
			t.Errorf("solo is not queued on cap 1: %v", lines(t))
		}
		// The round that queued solo fires one more, for its own lines;
		// the cap is raised once that one is over, and nothing else happens.
		if !has("watch : changed: the history") {
			t.Errorf("no round after the first: %v", lines(t))
		}
		if release, ok := loop.Turn(t.Context(), "acme"); ok {
			release()
		}
		_ = os.WriteFile(p.file, []byte(strings.Replace(string(roster), "cap = 1\n", "cap = 10\n", 1)), 0o600)
		if !has("started solo") {
			t.Errorf("solo did not start once the cap was raised: %v", lines(t))
		}
		cancel()
		return <-done
	})
	_ = os.WriteFile(p.file, []byte("not = [toml"), 0o600)
	out, _ := capture(t, func() int {
		if reread(t.Context(), fl) != fl {
			t.Error("a roster that does not read replaced the one the watch holds")
		}
		return 0
	})
	if !strings.Contains(out, "keep the roster they last read") {
		t.Errorf("a roster that does not read is not said:\n%s", out)
	}
}

// skein's own folders can be in its config folder, as they are on Windows,
// where State, Cache and plugins are beside machine.toml: one made there is
// no change of the roster, and machine.toml or machine.md appearing is.
//
// What it costs when this fails: skein's own write starts a round that says
// the config changed, or a machine.md a person adds reaches no round.
func TestAFolderSkeinMakesBesideMachineTomlIsNoChange(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, fmt.Sprintf(twoTops, 1))
	config := envDirs(t).Config
	for _, c := range []struct {
		name  string
		make  func(path string) error
		moves bool
	}{
		{name: "Made", make: func(path string) error { return os.Mkdir(path, 0o700) }},
		{name: "machine.md", make: func(path string) error { return os.WriteFile(path, []byte("# this machine\n"), 0o600) }, moves: true},
		{name: "machine.toml", make: func(path string) error { return os.WriteFile(path, nil, 0o600) }, moves: true},
	} {
		if err := os.MkdirAll(config, 0o700); err != nil {
			t.Fatal(err)
		}
		// an hour old, so what is made in it moves its time on any clock
		if then := time.Now().Add(-time.Hour); os.Chtimes(config, then, then) != nil {
			t.Fatal("the config folder's time could not be set")
		}
		fl, code := openFleet(envDirs(t), p.file)
		if fl == nil {
			t.Fatal(code)
		}
		path := filepath.Join(config, c.name)
		if err := c.make(path); err != nil {
			t.Fatal(err)
		}
		want := ""
		if c.moves {
			want = path
		}
		if got, moved := fl.treePrint().Seen().Moved(); moved != c.moves || got != want {
			t.Errorf("%s made: moved %v at %q, want %v at %q", c.name, moved, got, c.moves, want)
		}
	}
}

// #143, revising D13: where machine.toml's [clones] names the person's own
// clone of a repo, setup prints no clone and no trust line for it, and the
// agents' worktrees hang off it, made by their starts (G-605). Where it names none, a clone setup can
// see beside the fleet folder is suggested as a [clones] line, never
// written or used, and the clone into the home is the start's (G-604).
//
// What it costs when this fails: every project makes a second clone of a
// repo the operator already has, on a disk that is tight.
func TestSetupHangsWorktreesOffThePersonsClone(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	bin := skeinIn(t, isolate.TempDir(t))
	swap(t, &skeinPath, func() string { return bin })
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" }) // the installed skein (B-652)
	dryRun(t, true)
	fleet := filepath.Dir(p.file)
	beside := filepath.Join(filepath.Dir(fleet), "acme")
	git(t, "", "init", "-q", beside)
	git(t, beside, "remote", "add", "origin", "git@github.com:me/acme.git")
	out, code := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	want := fmt.Sprintf("suggested: your clone %s is me/acme; to hang its worktrees off it and clone nothing, add to machine.toml's [clones]: %q = %q", beside, "me/acme", beside)
	if code != 0 || !strings.Contains(flat, want) || strings.Contains(out, "gh repo clone") {
		t.Errorf("no [clones]: exit %d, want the suggestion and no clone line:\n%s", code, out)
	}
	mt := filepath.Join(envDirs(t).Config, "machine.toml")
	if exists(mt) {
		t.Fatal("a suggestion wrote machine.toml")
	}
	if err := os.MkdirAll(filepath.Dir(mt), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mt, []byte(fmt.Sprintf("[clones]\n%q = %q\n", "me/acme", beside)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
	if code != 0 || strings.Contains(out, "gh repo clone") || strings.Contains(out, "trust it once") || strings.Contains(out, "suggested") ||
		strings.Contains(out, "worktree add") {
		t.Errorf("with [clones]: exit %d, want no clone and no worktree line:\n%s", code, out)
	}
}

// #143: each agent's scratch folder is in skein's state, made at its start
// and passed with --add-dir, so it may write there; git never sees it.
//
// What it costs when this fails: scratch goes back into the worktree,
// behind an exclude every worktree shares, where the unsaved-work check
// can't see it.
func TestAStartMakesTheAgentsScratchOutsideItsWorktree(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	wt := p.worktree(t, "hub")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) }); code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	scratch, _ := envDirs(t).Scratch("acme", "hub")
	if fi, err := os.Stat(scratch); err != nil || !fi.IsDir() {
		t.Fatalf("no scratch folder at %s: %v", scratch, err)
	}
	if rel, err := filepath.Rel(wt, scratch); err == nil && !strings.HasPrefix(rel, "..") {
		t.Errorf("scratch %s is inside the worktree %s", scratch, wt)
	}
	if c := strings.Join(p.fake.Started["hub"].Argv, " "); !strings.Contains(c, "--add-dir "+scratch) {
		t.Errorf("the launch lacks --add-dir %s:\n%s", scratch, c)
	}
}

// G-516: stop takes several names. hub is told and idle; builder never
// hears its request. Each is checked on its own, so builder's refusal does
// not hold hub, and the summary says which stopped. A name the roster lacks
// or one given twice is an error that names it, and names do not mix with
// --all or --team.
//
// What it costs when this fails: stopping three agents is three commands
// and three waits, or one refusal that leaves the rest running.
func TestStopTakesSeveralNamesAndChecksEachOnItsOwn(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	p.fake.Hold("acme", "hub")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"hub": "idle", "builder": "idle"})
	b, _ := os.ReadFile(filepath.Join(p.claude, "fake-agents.json"))
	var list []struct{ SessionID, Name string }
	_ = json.Unmarshal(b, &list)
	for _, s := range list {
		if s.Name == "hub" {
			if _, err := marks.Ask(t.Context(), envDirs(t), "acme", "hub", marks.Request{Session: s.SessionID, By: "operator", Asked: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if d, _ := marks.Deliver(envDirs(t), "acme", "hub", s.SessionID, false); d != marks.Tell {
				t.Fatal("hub was not told")
			}
		}
	}
	for _, o := range []StopOptions{
		{Names: []string{"hub", "nobody"}}, {Names: []string{"hub", "hub"}},
		{Names: []string{"hub", "builder"}, All: true}, {Names: []string{"hub", "builder"}, Team: "core"},
	} {
		o.File = p.file
		if out, code := capture(t, func() int { return Stop(o) }); code != ending.Code(ending.Usage) {
			t.Errorf("%+v: exit %d\n%s", o, code, out)
		}
	}
	dryRun(t, true)
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Names: []string{"hub", "builder"}}) })
	if code != 0 || !strings.Contains(out, "dry run, nothing asked") {
		t.Fatalf("dry: exit %d\n%s", code, out)
	}
	dryRun(t, false)
	out, code = capture(t, func() int {
		return Stop(StopOptions{File: p.file, Names: []string{"hub", "builder"}, Wait: 300 * time.Millisecond})
	})
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "1 stood down clean, 1 refused, 0 not running") || !strings.Contains(out, "builder has not settled in 300ms") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// G-516: stop --all leaves out the agent that ran it, found by SKEIN_AGENT
// or, for an adopted session that sets none, by the session it runs in, and
// says so. A Claude session no agent holds cannot be told from a stranger,
// so --all refuses and nothing is asked.
//
// What it costs when this fails: a lead that stops the fleet stands itself
// down mid-command.
func TestStopAllLeavesOutTheCaller(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	p.fake.Hold("acme", "hub")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"hub": "idle", "builder": "idle"})
	b, _ := os.ReadFile(filepath.Join(p.claude, "fake-agents.json"))
	var list []struct{ SessionID, Name string }
	_ = json.Unmarshal(b, &list)
	sid := map[string]string{}
	for _, s := range list {
		sid[s.Name] = s.SessionID
	}
	dryRun(t, true)
	dry := func() (string, int) {
		return capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) })
	}

	t.Setenv("SKEIN_AGENT", "hub")
	t.Setenv("SKEIN_FLEET", "acme")
	out, code := dry()
	if code != 0 || !strings.Contains(out, "left out: hub") || strings.Contains(out, "hub would stay") || !strings.Contains(out, "builder would stay stopped") {
		t.Errorf("SKEIN_AGENT: exit %d\n%s", code, out)
	}

	t.Setenv("SKEIN_AGENT", "")
	t.Setenv("SKEIN_FLEET", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", sid["hub"])
	out, code = dry()
	if code != 0 || !strings.Contains(out, "left out: hub") || strings.Contains(out, "hub would stay") {
		t.Errorf("adopted session: exit %d\n%s", code, out)
	}

	t.Setenv("CLAUDE_CODE_SESSION_ID", "99999999-9999-4999-8999-999999999999")
	out, code = dry()
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "no agent of the roster holds") || strings.Contains(out, "would stay stopped") {
		t.Errorf("a stranger: exit %d\n%s", code, out)
	}

	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	out, code = dry()
	if code != 0 || strings.Contains(out, "left out") || !strings.Contains(out, "builder, hub would stay") && !strings.Contains(out, "hub, builder would stay") {
		t.Errorf("a person: exit %d\n%s", code, out)
	}
}

// endsOnWait is a fleetAfter whose first wait ends the session its test
// names, as a stood-down claude exiting while skein waits for it to settle.
func endsOnWait(end func()) func(time.Duration) <-chan time.Time {
	var once sync.Once
	return func(d time.Duration) <-chan time.Time {
		once.Do(end)
		return time.After(d)
	}
}

// B-604: a stop whose session ends while it waits settles as "the session
// has ended", and the close then has no listed session to take a handle
// from. It closes with the handle the stop began with, says so, and leaves
// the agent closed, not held with a failure printed.
//
// What it costs when this fails: a clean stand-down prints `closing it
// failed: 's handle for  was given to superset` with both names blank, and
// the agent stays held by the stop.
func TestAStopWhoseSessionEndsWhileItWaitsStillCloses(t *testing.T) {
	p := newProject(t, `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	swap(t, &fleetAfter, endsOnWait(func() {
		p.session(t, map[string]string{})
		p.fake.Gone("acme", "builder")
	}))
	dryRun(t, false)
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != 0 || strings.Contains(out, "failed") || !strings.Contains(out, "builder") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if _, err := marks.Read(envDirs(t), "acme", "builder"); !errors.Is(err, marks.ErrNone) {
		t.Error("the request outlived the close")
	}
}

// B-650: the Superset launcher looks an agent started before folders were
// kept up in the roster, by the folder a start of it computes: an agent's
// own dir, else <home>/agents/<name>, and nothing for a name the roster
// does not hold.
//
// What it costs when this fails: the Superset launcher misses an agent started before folders were kept, or invents a folder for a name the roster does not hold (B-650).
func TestRosterFolderIsTheFolderAStartOfThatAgentRunsIn(t *testing.T) {
	f := &domainroster.Formation{Project: "acme", Home: "/h/acme", Agents: []domainroster.Agent{{Name: "hub"}, {Name: "e2e", Dir: "/w/e2e"}}}
	got := rosterFolder(envDirs(t), f)
	for agent, want := range map[string]string{"hub": "/h/acme/agents/hub", "e2e": "/w/e2e", "ghost": ""} {
		if d := got(agent); d != filepath.FromSlash(want) {
			t.Errorf("rosterFolder(%s) = %q, want %q", agent, d, want)
		}
	}
}

// commandBinding writes builder's binding as a command's account override
// leaves it (G-624).
func commandBinding(t *testing.T, session string) {
	t.Helper()
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "builder", SessionID: session, Home: "work", AccountBy: bound.AccountByCommand}); err != nil {
		t.Fatal(err)
	}
}

// wantAccountBy holds builder's binding to who chose its home, and to
// nothing else of it having changed.
func wantAccountBy(t *testing.T, want string) {
	t.Helper()
	if b, _ := bound.Read(t.Context(), envDirs(t), "acme", "builder"); b.AccountBy != want || b.Home != "work" || b.SessionID == "" {
		t.Errorf("account_by %q, want %q: %+v", b.AccountBy, want, b)
	}
}

// Each agent gets its own TMPDIR beside its scratch, in skein's
// state, made at its start and passed in the launch's environment, so its temp
// files are counted with the agent and pruned with its scratch.
//
// What it costs when this fails: every agent's temp files pile up in one
// shared TMPDIR (47 GB on 28 Nov), counted against no one.
func TestAStartGivesTheAgentItsOwnTmpdir(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.worktree(t, "hub")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) }); code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	tmp, err := envDirs(t).Tmp("acme", "hub")
	if err != nil {
		t.Fatal(err)
	}
	names, err := goproc.TempEnv(tmp)
	if err != nil || len(names) == 0 {
		t.Fatalf("no variable names a temp folder: %v", err)
	}
	for _, kv := range names {
		k, _, _ := strings.Cut(kv, "=")
		if got := p.fake.Started["hub"].Env[k]; got != tmp {
			t.Errorf("the launch's %s is %q, want %q", k, got, tmp)
		}
	}
	if fi, err := os.Stat(tmp); err != nil || !fi.IsDir() {
		t.Errorf("no tmp folder at %s: %v", tmp, err)
	}
	scratch, _ := envDirs(t).Scratch("acme", "hub")
	if filepath.Dir(tmp) != filepath.Dir(scratch) {
		t.Errorf("tmp %s is not beside scratch %s", tmp, scratch)
	}
}
