package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// builder reports to hub, which runs only when started: a top agent is
// never stood down idle.
const asleepRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[[agent]]
name     = "hub"
role     = "lead"
repo     = "me/acme"
worktree = "hub"
start    = "on-demand"

[[agent]]
name         = "builder"
role         = "builder"
repo         = "me/acme"
worktree     = "builder"
reports_to   = "hub"
`

// newAsleepProject is asleepRoster's project, with builder's idle_timeout
// of 30m in its own file, agents/builder.toml.
func newAsleepProject(t *testing.T) *project {
	t.Helper()
	p := newProject(t, asleepRoster)
	dir := filepath.Join(filepath.Dir(p.file), "agents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "builder.toml"), []byte("idle_timeout = \"30m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// idleFor is Claude's record of builder's listed session: idle since d ago.
func (p *project) idleFor(t *testing.T, d time.Duration) {
	t.Helper()
	p.idleAt(t, time.Now().Add(-d))
}

// idleAt is Claude's record of builder's listed session: idle since at.
func (p *project) idleAt(t *testing.T, at time.Time) {
	t.Helper()
	sessions := filepath.Join(p.claude, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"pid":%d,"cwd":%q,"sessionId":"11111111-1111-4111-8111-111111111110","status":"idle","procStart":"a","statusUpdatedAt":%d}`,
		alive(), filepath.Join(p.home, "agents", "builder"), at.UnixMilli())
	if err := os.WriteFile(filepath.Join(sessions, fmt.Sprintf("%d.json", alive())), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	swap(t, &proc.StartOf, func(int) (string, error) { return "a", nil })
}

// startedFresh has the ledger say builder started fresh: only such an agent
// with no ticket is stood down for being idle.
func startedFresh(t *testing.T) {
	t.Helper()
	if err := ledger.Append(envDirs(t), ledger.Line{At: time.Now().Add(-time.Hour), Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"}); err != nil {
		t.Fatal(err)
	}
}

func asleepHold(t *testing.T) (plan.Stop, bool) {
	t.Helper()
	path := holdsOf(envDirs(t), "acme")
	h, err := path.ReadStopped()
	if err != nil {
		t.Fatal(err)
	}
	s, ok := h["builder"]
	return s, ok && s.Reason == plan.Asleep
}

// An idle sleep is skein's, whoever ran the round: up from a
// person's shell, where every command of theirs says operator, holds builder
// asleep by skein for idle_timeout at the round's time, and asks its stand-down
// as skein; and a person's own stop still records the command they ran.
//
// What it costs when this fails: the fleet's holds say the operator held an
// agent the Engine put to sleep at 3 a.m., and its lead asks a person who did
// nothing whether it was a hold or a restart.
func TestAnIdleSleepsHoldNamesSkein(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newAsleepProject(t)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"builder": "idle", "hub": "idle"})
	p.idleFor(t, 31*time.Minute)
	startedFresh(t)
	dryRun(t, false)
	if caller() != formation.Operator {
		t.Fatalf("the test's own commands say %q, want the operator's", caller())
	}
	before := time.Now().Add(-time.Second)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || !strings.Contains(out, "past its idle_timeout of 30m") {
		t.Fatalf("up: exit %d:\n%s", code, out)
	}
	h, ok := asleepHold(t)
	if !ok || h.By != plan.BySkein || h.For != plan.IdleTimeout || h.At.Before(before) || h.At.After(time.Now()) {
		t.Errorf("the idle sleep's hold: %+v (asleep %v), want by %s for %s at the round's time", h, ok, plan.BySkein, plan.IdleTimeout)
	}
	if r, err := marks.Read(envDirs(t), "acme", "builder"); err != nil || r.By != plan.BySkein {
		t.Errorf("the idle sleep's stand-down request: %+v %v, want asked by %s", r, err, plan.BySkein)
	}
	path := holdsOf(envDirs(t), "acme")
	if err := path.HoldStopped(t.Context(), []string{"hub"}, names.Stop+" hub", time.Now()); err != nil {
		t.Fatal(err)
	}
	if s, ok := path.PersonsStop("hub"); !ok || s.By != names.Stop+" hub" {
		t.Errorf("a person's stop: %+v %v, want by the command they ran", s, ok)
	}
}

// Through up: an agent idle past its idle_timeout is asked to
// stand down and held asleep, left while it has not settled, closed once it
// has, clean and pushed (R3); up leaves it asleep, status says so,
// and start NAME wakes it.
//
// What it costs when this fails: idle_timeout turns nothing, and an idle
// agent holds its seat all night; or an agent put to sleep is woken by the
// next up, or never woken at all.
func TestUpPutsAnIdleAgentToSleep(t *testing.T) {
	p := newAsleepProject(t)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"builder": "idle", "hub": "idle"})
	p.idleFor(t, 31*time.Minute)
	startedFresh(t)
	dryRun(t, false)
	up := func(want string) string {
		t.Helper()
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("up: exit %d, want %q:\n%s", code, want, out)
		}
		return out
	}

	up("builder  idle 31m0s, past its idle_timeout of 30m")
	r, err := marks.Read(envDirs(t), "acme", "builder")
	if err != nil || r.Session != "11111111-1111-4111-8111-111111111110" {
		t.Fatalf("the request: %+v %v", r, err)
	}
	if _, ok := asleepHold(t); !ok || p.closes() != 0 {
		t.Fatalf("held asleep %v, closes %d", ok, p.closes())
	}

	up("asked to stand down: waits for it to settle")
	if p.closes() != 0 {
		t.Fatal("closed before it settled")
	}

	if d, _ := marks.Deliver(envDirs(t), "acme", "builder", r.Session, false); d != marks.Tell {
		t.Fatal("not told")
	}
	up("builder  asked to stand down, and it has: closes it")
	if p.closes() != 1 {
		t.Fatalf("closes %d", p.closes())
	}
	if _, err := marks.Read(envDirs(t), "acme", "builder"); !errors.Is(err, marks.ErrNone) {
		t.Error("the request outlived the close")
	}
	if _, ok := asleepHold(t); !ok {
		t.Fatal("the close let the asleep hold go")
	}

	// Its claude has exited: the list and the record no longer have it.
	p.session(t, map[string]string{"hub": "idle"})
	_ = os.Remove(filepath.Join(p.claude, "sessions", fmt.Sprintf("%d.json", alive())))
	up(plan.AsleepNote)
	if len(p.starts()) != 0 {
		t.Fatalf("up woke it: %v", p.starts())
	}
	if _, ok := asleepHold(t); !ok {
		t.Fatal("up let the asleep hold go")
	}
	rep, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 || len(rep.Agents) != 2 || rep.Agents[1].Note != plan.AsleepNote {
		t.Errorf("status: exit %d %+v", code, rep.Agents)
	}

	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("start builder: exit %d, starts %v\n%s", code, p.starts(), out)
	}
	if _, ok := asleepHold(t); ok {
		t.Error("start left it held asleep")
	}
}

// R3: a sleep whose close is refused over unsaved work lets the
// hold go and leaves the agent running, and it is not asked again while it
// has not worked since; never is never asked at all, and start NAME of an
// idle agent never stands it down.
//
// What it costs when this fails: an agent with unsaved work is asked every
// round, a turn each time, or put down.
func TestASleepRefusedOverUnsavedWorkIsNotAskedAgain(t *testing.T) {
	p := newAsleepProject(t)
	dir := p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"builder": "idle", "hub": "idle"})
	p.idleFor(t, 31*time.Minute)
	startedFresh(t)
	dryRun(t, false)
	_ = os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o600)

	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 || !strings.Contains(out, "builder   already running, idle 31 min.  talk to it: skein agent attach builder") {
		t.Fatalf("start builder, idle: exit %d\n%s", code, out)
	}
	if _, err := marks.Read(envDirs(t), "acme", "builder"); !errors.Is(err, marks.ErrNone) {
		t.Fatal("start builder asked it to stand down")
	}

	for range 2 {
		if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
			t.Fatalf("up: exit %d", code)
		}
	}
	r, _ := marks.Read(envDirs(t), "acme", "builder")
	if d, _ := marks.Deliver(envDirs(t), "acme", "builder", r.Session, false); d != marks.Tell {
		t.Fatal("not told")
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "left running: 1 changed path not committed (R3)") || p.closes() != 0 {
		t.Fatalf("refused: exit %d closes %d\n%s", code, p.closes(), out)
	}
	if _, ok := asleepHold(t); ok {
		t.Fatal("a refused sleep kept its hold")
	}
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || strings.Contains(out, "to stand down") {
		t.Fatalf("asked again, not having worked since: exit %d\n%s", code, out)
	}
	if again, _ := marks.Read(envDirs(t), "acme", "builder"); again.Nonce != r.Nonce {
		t.Error("a new request was written")
	}
}

// From a fleet's night run: a stop refused over unsaved work ends,
// and its agent, held down, saves its work and settles again; the watch's
// next round closes it by stop's own check, and leaves it held down. One
// that settles with its work still unsaved, at a question to its person,
// is refused once for each time it settles, never every round.
//
// What it costs when this fails: an agent that stood down clean and pushed
// stays open, "running, idle", holding a seat a queued one waits for,
// until a second skein agent stop.
func TestAWatchClosesAStopHeldAgentThatSettlesClean(t *testing.T) {
	p := newAsleepProject(t)
	dir := p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	p.idleFor(t, time.Minute)
	dryRun(t, false)
	_ = os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o600)
	tellNextRequest("acme", "builder")
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "1 changed path not committed") {
		t.Fatalf("the stop: exit %d\n%s", code, out)
	}
	round := func() string {
		t.Helper()
		out, _ := capture(t, func() int {
			fl, code := openFleet(envDirs(t), p.file)
			if fl == nil {
				return code
			}
			fl.Watching = true
			pl, code := planFor(context.Background(), fl)
			if code != 0 {
				return code
			}
			printPlan(pl)
			plan.Apply(context.Background(), pl, fl.Agents, fl.World.Observed, fl.deps(t.Context(), nil))
			return 0
		})
		return out
	}
	refusals := func() int { return strings.Count(strings.Join(lines(t), "\n"), "refused stop builder") }
	// settled again after the last refusal, by the times the watch compares:
	// the session idle 1ms after the refusal's own time, and that moment past
	// before the next round, so its refusal comes after it, whatever the
	// load (a 20ms sleep against a file's coarse time missed it)
	settle := func() {
		t.Helper()
		rq, err := marks.Read(envDirs(t), "acme", "builder")
		if err != nil {
			t.Fatal(err)
		}
		at := marks.RefusedAt(envDirs(t), "acme", "builder", rq).Add(time.Millisecond)
		if wait := time.Until(at.Add(time.Millisecond)); wait > 0 {
			time.Sleep(wait)
		}
		p.idleAt(t, at)
	}

	for range 2 {
		if out := round(); !strings.Contains(out, "running, idle") || p.closes() != 0 || refusals() != 1 {
			t.Fatalf("not having worked since the refusal: closes %d, refusals %d\n%s", p.closes(), refusals(), out)
		}
	}

	// Settled again, still unsaved: refused once, then left.
	settle()
	if out := round(); !strings.Contains(out, "unsaved: 1 changed path not committed") || p.closes() != 0 || refusals() != 2 {
		t.Fatalf("settled unsaved: closes %d\n%s", p.closes(), out)
	}
	for range 2 {
		if out := round(); p.closes() != 0 || refusals() != 2 {
			t.Fatalf("refused every round: closes %d, refusals %d\n%s", p.closes(), refusals(), out)
		}
	}

	git(t, dir, "add", "wip.txt")
	git(t, dir, "-c", "user.email=a@example.com", "-c", "user.name=a", "commit", "-q", "-m", "wip")
	git(t, dir, "push", "-q")
	settle()
	if out := round(); !strings.Contains(out, "held down by a stop that was refused") || p.closes() != 1 {
		t.Fatalf("settled clean and pushed: closes %d\n%s", p.closes(), out)
	}
	if !strings.Contains(strings.Join(lines(t), "\n"), "closed builder: closed: stood down clean") {
		t.Errorf("the close is not logged: %v", lines(t))
	}
	path := holdsOf(envDirs(t), "acme")
	if h, err := path.ReadStopped(); err != nil || h["builder"].Reason != "" || h["builder"].By == "" {
		t.Errorf("the close let its stop's hold go: %+v %v", h, err)
	}
}

// Through up: an on-demand agent's pane left dead, by /exit
// or a kill, is closed and nothing starts.
//
// What it costs when this fails: the watch restarts an on-demand agent
// every time it ends.
func TestUpClosesAnOnDemandAgentsDeadPane(t *testing.T) {
	for _, exit := range []int{0, 137} {
		p := newProject(t, strings.Replace(asleepRoster, `reports_to   = "hub"`, "reports_to   = \"hub\"\nstart        = \"on-demand\"", 1))
		p.worktree(t, "builder")
		p.fake.Hold("acme", "builder")
		p.fake.Exit("acme", "builder", exit)
		if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
		dryRun(t, false)
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		if code != 0 || !strings.Contains(out, "on-demand, and its process exited: closes its pane") || p.closes() != 1 || len(p.starts()) != 0 {
			t.Fatalf("exit %d: up exit %d, closes %d, starts %v\n%s", exit, code, p.closes(), p.starts(), out)
		}
	}
}

// Through up: an on-demand agent's pane left dead by a host
// reboot is restarted, and its worktree untouched; with no reboot since its
// last start, or with the boot time unread, it is closed and left down.
//
// What it costs when this fails: after a host crash the first plan sleeps
// every on-demand agent the crash killed.
func TestUpRestartsAnOnDemandAgentTheHostRebootKilled(t *testing.T) {
	for _, c := range []struct {
		name     string
		bootAgo  time.Duration // zero: unread
		restarts bool
	}{{"rebooted", time.Hour, true}, {"no reboot since", 5 * time.Hour, false}, {"boot unread", 0, false}} {
		t.Run(c.name, func(t *testing.T) {
			// [sweep] restart would start it again for its uncommitted file
			// whatever the boot: this is the reboot's restart alone.
			p := newProject(t, strings.Replace(asleepRoster, `reports_to   = "hub"`, "reports_to   = \"hub\"\nstart        = \"on-demand\"", 1)+"\n[sweep]\nrestart = false\n")
			dir := p.worktree(t, "builder")
			_ = os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o600)
			p.fake.Hold("acme", "builder")
			p.fake.Exit("acme", "builder", 137)
			p.fake.Hold("acme", "hub")
			p.session(t, map[string]string{"hub": "idle"})
			_ = ledger.Append(envDirs(t), ledger.Line{At: time.Now().Add(-2 * time.Hour), Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"})
			swap(t, &MachineInfo, func(string) machine.Info {
				if c.bootAgo == 0 {
					return machine.Info{Unread: []string{"boot time: kern.boottime: not read"}, Disk: roomyDisk}
				}
				b := time.Now().Add(-c.bootAgo)
				return machine.Info{Boot: &b, Disk: roomyDisk}
			})
			dryRun(t, false)
			out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
			if c.restarts {
				if code != 0 || !strings.Contains(out, "a crash, not an exit") || p.closes() != 1 || len(p.starts()) != 1 {
					t.Fatalf("up exit %d, closes %d, starts %v\n%s", code, p.closes(), p.starts(), out)
				}
			} else if code != 0 || strings.Contains(out, "a crash, not an exit") || len(p.starts()) != 0 || p.closes() != 1 {
				t.Fatalf("up exit %d, closes %d, starts %v\n%s", code, p.closes(), p.starts(), out)
			}
			if c.name == "boot unread" && !strings.Contains(out, "boot time unread") {
				t.Errorf("no word of the unread boot time:\n%s", out)
			}
			if b, err := os.ReadFile(filepath.Join(dir, "wip.txt")); err != nil || string(b) != "x" {
				t.Errorf("the worktree changed: %q %v", b, err)
			}
		})
	}
}

// memoryShort is a machine 150 MB short of its memory floor for one start.
func memoryShort(t *testing.T) {
	t.Helper()
	mt := filepath.Join(envDirs(t).Config, "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, []byte("[memory]\navailable = \"6G\"\n"), 0o600)
	swap(t, &MachineInfo, func(string) machine.Info {
		a := int64(6<<30 + 100<<20)
		return machine.Info{Available: &a, Disk: roomyDisk}
	})
}

// Through up: a start that waits on the cap, or on memory,
// parks the agent idle longest at its prompt, its unsaved work kept, with
// the run log and status saying for whom; the next round starts the waiter.
// The hub, a top agent, is never parked.
//
// What it costs when this fails: a queued agent waits behind an idle one
// for its whole idle_timeout, or room is made by a stand-down's push.
func TestAStartWaitingOnRoomParksAnIdleAgent(t *testing.T) {
	for _, on := range []string{"cap", "memory"} {
		t.Run(on, func(t *testing.T) { roomFor(t, on) })
	}
}

// idleDrift is the seconds a loaded run adds to an idle time the test
// stamped against the real clock.
var idleDrift = regexp.MustCompile(`idle 1m[0-9]s`)

// idleRow is a pause line's own time, which moves with how long the test runs.
var idleRow = regexp.MustCompile(`idle for [^\n]+`)

// idleSettled is s with a minute's idle time read as the 1m0s the test stamped.
func idleSettled(s string) string { return idleDrift.ReplaceAllString(s, "idle 1m0s") }

// roomFor is the test's run for a start that waits on on.
func roomFor(t *testing.T, on string) {
	roster := asleepRoster + `
[[agent]]
name       = "newbie"
role       = "builder"
repo       = "me/acme"
worktree   = "newbie"
reports_to = "hub"
`
	if on == "memory" {
		roster = strings.Replace(roster, "cap = 2", "cap = 3", 1)
	}
	p := newProject(t, roster)
	dir := p.worktree(t, "builder")
	p.worktree(t, "newbie")
	_ = os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o600)
	p.fake.Hold("acme", "builder")
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"builder": "idle", "hub": "idle"})
	p.idleFor(t, time.Minute)
	if on == "memory" {
		memoryShort(t)
	}
	dryRun(t, false)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	out = idleSettled(out)
	want := "builder  idle 1m0s at its prompt, the longest, and newbie waits on " + map[string]string{"cap": "the cap", "memory": "memory"}[on]
	if code != ending.Code(ending.Failed) && code != 0 && code != ending.Code(ending.Refused) || !strings.Contains(out, want) || p.closes() != 1 || len(p.starts()) != 0 {
		t.Fatalf("up: exit %d closes %d starts %v\n%s", code, p.closes(), p.starts(), out)
	}
	if _, err := marks.Read(envDirs(t), "acme", "builder"); !errors.Is(err, marks.ErrNone) {
		t.Error("making room asked for a stand-down")
	}
	if got := idleSettled(strings.Join(lines(t), "\n")); !strings.Contains(got, "parked builder: paused: idle 1m0s at its prompt, the longest, and newbie waits on") {
		t.Errorf("the run log:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "wip.txt")); string(b) != "x" {
		t.Errorf("its unsaved work: %q", b)
	}

	p.session(t, map[string]string{"hub": "idle"})
	_ = os.Remove(filepath.Join(p.claude, "sessions", fmt.Sprintf("%d.json", alive())))
	rep, _ := ReadStatus(context.Background(), envDirs(t), p.file)
	if len(rep.Agents) != 3 || !strings.Contains(idleSettled(rep.Agents[1].Note), "made room: idle 1m0s at its prompt, the longest, and newbie waits on") {
		t.Errorf("status: %+v", rep.Agents)
	}
	if on == "memory" {
		return // the floor still holds newbie: the fake's memory does not change
	}
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !slices.Equal(p.starts(), []string{"newbie"}) {
		t.Fatalf("the next round: exit %d starts %v\n%s", code, p.starts(), out)
	}
	// The waiter's start says, as every start does, whether it is a resume
	// or fresh, and why.
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "started newbie: declared, not running; fresh: ") &&
		!strings.Contains(got, "started newbie: declared, not running; resume: ") {
		t.Errorf("the waiter's start does not say resume or fresh:\n%s", got)
	}
}

// skein agent start NAME on a full cap names the agent that makes room, and
// parks it; a dry run parks nothing; a park the launcher refuses is
// said, and the start stays queued. It did what it could, exit 0, and says it
// starts by itself, with a pause line for each idle agent but its own lead.
//
// What it costs when this fails: a named start says it is queued and nobody
// knows who frees the seat, or the apply line parks nothing.
func TestAStartOnAFullCapSaysWhoMakesRoom(t *testing.T) {
	roster := asleepRoster + `
[[agent]]
name       = "newbie"
role       = "builder"
repo       = "me/acme"
worktree   = "newbie"
reports_to = "hub"
`
	p := newProject(t, roster)
	p.worktree(t, "builder")
	p.worktree(t, "newbie")
	p.fake.Hold("acme", "builder")
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"builder": "idle", "hub": "idle"})
	p.idleFor(t, time.Minute)
	start := func() (string, int) {
		out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "newbie"}) })
		return idleSettled(out), code
	}
	dryRun(t, true)
	out, code := start()
	if code != 0 || !strings.Contains(out, "newbie   would be queued: acme's share of this computer is 2 agents, and 2 are running") || !strings.Contains(out, "room would be made by pausing builder. It would start by itself when room frees.") || !strings.Contains(out, "make room now    skein agent pause builder") || strings.Contains(out, "skein agent pause hub") || p.closes() != 0 {
		t.Fatalf("dry run: exit %d closes %d\n%s", code, p.closes(), out)
	}
	golden(t, "screen-start-queued.txt", idleRow.ReplaceAllString(out, "idle for 1 min"))
	runs, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 0 {
		t.Errorf("start of one that runs: exit %d", code)
	}
	golden(t, "screen-start-running.txt", runs)
	dryRun(t, false)
	p.fake.Fail["close"] = errors.New("pane is busy")
	out, code = start()
	if code != 0 || !strings.Contains(out, "not paused: builder") || !strings.Contains(out, "so it stays queued") || len(p.starts()) != 0 {
		t.Fatalf("a refused park: exit %d starts %v\n%s", code, p.starts(), out)
	}
	// the fake spends a failure on its first call, the refused close above
	out, code = start()
	if code != 0 || !strings.Contains(out, "newbie   queued: acme's share of this computer is 2 agents, and 2 are running") || !strings.Contains(out, "room is being made by pausing builder. It starts by itself when room frees.") || p.closes() != 2 {
		t.Fatalf("apply: exit %d closes %d\n%s", code, p.closes(), out)
	}
}

// An exited, on-demand agent whose pane the launcher still lists after
// the close is closed once, not again every round. Twelve of them through
// three rounds append their twelve closes and nothing after.
//
// What it costs when this fails: the watch writes a closed line per agent
// per round, its own write wakes the next round, and runs.jsonl grows by
// 90,000 lines in four days.
func TestAnExitedClosedAgentIsNotClosedAgainEachRound(t *testing.T) {
	roster := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"
	var names []string
	for i := range 12 {
		n := fmt.Sprintf("svc-%d", i)
		names = append(names, n)
		roster += fmt.Sprintf("\n[[agent]]\nname = %q\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = %q\nstart = \"on-demand\"\n", n, n)
	}
	p := newProject(t, roster)
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	for _, n := range names {
		p.worktree(t, n)
	}
	var after []int
	for range 3 {
		for _, n := range names {
			p.fake.Hold("acme", n)
			p.fake.Exit("acme", n, 0)
		}
		if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
			t.Fatalf("up exit %d", code)
		}
		after = append(after, len(lines(t)))
	}
	if after[0] != 12 || after[1] != after[0] || after[2] != after[0] {
		t.Errorf("runs.jsonl lines after each round: %v, want 12 and no more", after)
	}
	if p.closes() != 12 {
		t.Errorf("%d closes in three rounds, want 12", p.closes())
	}
}
