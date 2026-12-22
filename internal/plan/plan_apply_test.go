package plan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// argv is a fake launcher that keeps each start's command line.
type argv struct {
	*fakelauncher.Launcher
	got map[string][]string
}

func (l *argv) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	l.got[agent] = c.Argv
	return l.Launcher.Start(ctx, project, agent, c)
}

// Applied: the restart of a pane with no conversation runs claude
// with a new --session-id, never --resume; and a resume asked of a
// session known to have none is refused before the pane is closed.
func TestARestartWithNoConversationRunsANewSessionID(t *testing.T) {
	ctx := context.Background()
	one := 1
	x := &applied{l: fakelauncher.New()}
	l := &argv{Launcher: x.l, got: map[string][]string{}}
	dead := x.l.Hold("acme", "hub")
	x.l.Exit("acme", "hub", 1)
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	obs := map[string]Observed{"hub": {Dead: true, Exit: &one, Handle: dead, Session: "5ccf4a28-1111-4111-8111-111111111111", Conversation: spec.No}}
	d := x.deps()
	d.Launcher = l
	p := Make(ctx, World{Project: "acme", Agents: agents, Observed: obs}, guards(9), t0)
	res := Apply(ctx, p, agents, obs, d)
	if len(res) != 1 || res[0].Did != ledger.Started || res[0].Err != "" {
		t.Fatalf("%+v", res)
	}
	line := strings.Join(l.got["hub"], " ")
	if !strings.Contains(line, "--session-id 0f1e2d3c-") || strings.Contains(line, "--resume") || strings.Contains(line, "5ccf4a28") {
		t.Errorf("argv: %s", line)
	}
	x.l.Calls = nil
	again := Plan{Project: "acme", Actions: []Action{{Do: Restart, Then: Resume, Agent: "hub"}}}
	if res := Apply(ctx, again, agents, obs, d); res[0].Err == "" || !strings.Contains(res[0].Err, "has no transcript") || len(x.l.Calls) != 0 {
		t.Errorf("a resume with no conversation: %+v, calls %v", res, x.l.Calls)
	}
}

// apply is a fake launcher and the real Claude runtime, recording.
type applied struct {
	l      *fakelauncher.Launcher
	lines  []spec.LedgerLine
	record []string
	flags  map[string][]string
	ids    int
}

func (x *applied) deps() Deps {
	return Deps{Launcher: x.l, Runtime: &claude.Claude{Alive: proc.Alive},
		Spec: func(_ context.Context, a Agent) (spec.StartSpec, error) {
			if a.Name == "broken" {
				return spec.StartSpec{}, errors.New("its worktree is not there")
			}
			return spec.StartSpec{Project: "acme", Agent: a.Name, Kind: a.Kind, Dir: "/w/" + a.Name}, nil
		},
		Record: func(_ context.Context, _ paths.Dirs, e config.Effective, flags ...string) error {
			x.record = append(x.record, e.Agent)
			if x.flags == nil {
				x.flags = map[string][]string{}
			}
			x.flags[e.Agent] = flags
			return nil
		},
		Log: func(_ context.Context, l spec.LedgerLine) error { x.lines = append(x.lines, l); return nil },
		NewID: func() (string, error) {
			x.ids++
			return "0f1e2d3c-4b5a-4968-8776-65544332211" + string(rune('0'+x.ids%10)), nil
		},
		Now: func() time.Time { return t0 }, By: "operator", LastQueued: map[string]string{}}
}

// Apply does what the plan says, in its order, and logs each with its
// reason: a start through the launcher with the runtime's line, a restart
// as close then resume, a failed start logged while the rest go on, and a
// queued agent logged once while its reason holds.
func TestApplyDoesThePlanAndLogsIt(t *testing.T) {
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	dead := x.l.Hold("acme", "b1")
	agents := []Agent{agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "", 1, 0), agent("broken", "builder", "", "", 2, 0), agent("late", "builder", "", "", 3, 0)}
	inst := Agent{Name: "scout-1a2b", Kind: "scout", Instance: true, Effective: config.Effective{Kind: "scout"}, Why: "https://github.com/acme/skein/issues/14"}
	obs := map[string]Observed{"b1": {Dead: true, Handle: dead, Session: "11111111-1111-4111-8111-111111111111"}}
	p := Plan{Project: "acme", Actions: []Action{
		{Do: Start, Agent: "hub", Reason: "declared, not running"},
		{Do: Restart, Then: Resume, Agent: "b1", Reason: "its process exited 137"},
		{Do: Start, Agent: "broken", Reason: "declared, not running"},
		{Do: Start, Agent: "scout-1a2b", Reason: "run: list callers"},
		{Do: Queued, Agent: "late", Reason: "cap 3 reached (3 running)", Position: 1},
	}}
	d := x.deps()
	res := Apply(ctx, p, append(agents, inst), obs, d)
	if len(res) != 4 || res[0].Did != ledger.Started || res[1].Did != ledger.Resumed || res[2].Err == "" || res[3].Did != ledger.Started {
		t.Fatalf("%+v", res)
	}
	calls := strings.Join(x.l.Calls, "; ")
	if calls != "start hub; close b1; start b1; start scout-1a2b" {
		t.Errorf("calls: %s", calls)
	}
	// broken's spec fails before its command is built, so nothing records
	// a config it never started with; each start records the flags its
	// command passed, a resume its own (G-052).
	if strings.Join(x.record, " ") != "hub b1 scout-1a2b" {
		t.Errorf("recorded %v", x.record)
	}
	if hub, b1 := x.flags["hub"], x.flags["b1"]; len(hub) == 0 || hub[0] != "--session-id" || len(b1) == 0 || b1[0] != "--resume" {
		t.Errorf("flags recorded: hub %q, b1 %q", hub, b1)
	}
	var log []string
	for _, l := range x.lines {
		log = append(log, l.Action+" "+l.Agent)
	}
	if strings.Join(log, ", ") != "started hub, resumed b1, failed broken, started scout-1a2b, queued late" {
		t.Errorf("log: %v", log)
	}
	if x.lines[0].Config != "0123456789ab" || x.lines[0].By != "operator" || x.lines[0].Reason != "declared, not running" {
		t.Errorf("%+v", x.lines[0])
	}
	// A start names the session it minted, a resume the one it picked
	// up, and a run the ticket its task names, for the index's work rows
	if l := x.lines[0]; l.Session == "" || l.Ticket != "" {
		t.Errorf("a start's session and ticket: %+v", l)
	}
	if l := x.lines[1]; l.Session != "11111111-1111-4111-8111-111111111111" {
		t.Errorf("a resume's session: %+v", l)
	}
	if l := x.lines[3]; l.Ticket != "acme/skein#14" || l.Session == "" || l.Session == x.lines[0].Session {
		t.Errorf("a run's session and ticket: %+v", l)
	}
	if l := x.lines[2]; l.Session != "" {
		t.Errorf("a failed start names a session: %+v", l)
	}
	n := len(x.lines)
	Apply(ctx, Plan{Project: "acme", Actions: p.Actions[4:]}, agents, obs, d)
	if len(x.lines) != n {
		t.Error("a queued agent was logged again with the same reason")
	}
	if res := Apply(ctx, Plan{Project: "acme", Actions: []Action{{Do: Resume, Agent: "hub"}}}, agents, map[string]Observed{}, d); res[0].Err == "" {
		t.Error("a resume with no session went through")
	}
}

// A start that fails at any step is reported with the step and logged,
// never half-recorded as started: a dead pane that will not close, a
// config that will not record, a spec, an id, the runtime and the launcher.
func TestEachStepOfAStartCanFailAndSaysWhich(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		act  Action
		mod  func(*Deps, *fakelauncher.Launcher)
		says string
	}{
		"close": {Action{Do: Restart, Then: Start, Agent: "b"}, func(_ *Deps, l *fakelauncher.Launcher) { l.Fail["close"] = boom }, "closing its dead pane"},
		"record": {Action{Do: Start, Agent: "b"}, func(d *Deps, _ *fakelauncher.Launcher) {
			d.Record = func(context.Context, paths.Dirs, config.Effective, ...string) error { return boom }
		}, "recording its config"},
		"id":      {Action{Do: Start, Agent: "b"}, func(d *Deps, _ *fakelauncher.Launcher) { d.NewID = func() (string, error) { return "", boom } }, "boom"},
		"runtime": {Action{Do: Start, Agent: "b"}, func(d *Deps, _ *fakelauncher.Launcher) { d.NewID = func() (string, error) { return "not-a-uuid", nil } }, "not a UUID"},
		"launch":  {Action{Do: Start, Agent: "b"}, func(_ *Deps, l *fakelauncher.Launcher) { l.Fail["start"] = boom }, "boom"},
	} {
		x := &applied{l: fakelauncher.New()}
		d := x.deps()
		c.mod(&d, x.l)
		res := Apply(ctx, Plan{Project: "acme", Actions: []Action{c.act}}, []Agent{agent("b", "builder", "", "", 0, 0)}, map[string]Observed{}, d)
		if len(res) != 1 || !strings.Contains(res[0].Err, c.says) || len(x.lines) != 1 || x.lines[0].Action != ledger.FailedAction {
			t.Errorf("%s: %+v %+v", name, res, x.lines)
		}
	}
	x := &applied{l: fakelauncher.New()}
	d := x.deps()
	d.Log, d.Now, d.Launched = nil, nil, func(context.Context, Agent, string) error { return boom }
	if res := Apply(ctx, Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "b"}}}, []Agent{agent("b", "builder", "", "", 0, 0)}, nil, d); res[0].Err != "" {
		t.Errorf("a lost session id is not a failed start: %+v", res)
	}
}

// With Claude's own list unread, what the launcher holds is left,
// its state unread, and every start is refused with what could not be
// read, 69, never "declared, not running". Applied, nothing starts and
// each refusal is logged once. Read, the same world plans its starts.
//
// What it costs when this fails: an agent running in tmux whose list
// can't be read is started a second time, on the same conversation.
func TestAnUnreadListRefusesEveryStart(t *testing.T) {
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	held, dead := x.l.Hold("acme", "hub"), x.l.Hold("acme", "b1")
	w := World{Project: "acme", Fleet: contract.Fleet{Running: 1},
		Agents: []Agent{agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "", 1, 0), agent("b2", "builder", "", "", 2, 0)},
		Observed: map[string]Observed{"hub": {Held: true, Handle: held, State: statecontract.Unknown, Why: "no live session record"},
			"b1": {Dead: true, Handle: dead, Session: "11111111-1111-4111-8111-111111111111"}},
		NoList: "default: claude agents --json: exit status 1"}
	p := Make(ctx, w, guards(5), t0)
	if got := actions(p); got != "leave hub, refused b1, refused b2" || !p.Blind() || p.Drift() {
		t.Fatalf("%s, blind %v\n%+v", got, p.Blind(), p.Actions)
	}
	if r := p.Actions[0].Reason; r != "held by the launcher; its state is unread: default: claude agents --json: exit status 1" {
		t.Errorf("the held agent: %q", r)
	}
	for _, a := range p.Actions[1:] {
		if a.Code != ending.Code(ending.Failed) || a.Then != "" || a.Reason != "claude's session list is unread: default: claude agents --json: exit status 1" {
			t.Errorf("%+v", a)
		}
	}
	d := x.deps()
	d.LastQueued = map[string]string{}
	for range 2 {
		if res := Apply(ctx, p, w.Agents, w.Observed, d); len(res) != 0 {
			t.Errorf("a refused plan started %+v", res)
		}
	}
	if len(x.l.Calls) != 0 {
		t.Errorf("the launcher was called: %v", x.l.Calls)
	}
	var log []string
	for _, l := range x.lines {
		log = append(log, l.Action+" "+l.Agent)
	}
	if strings.Join(log, ", ") != "refused b1, refused b2" {
		t.Errorf("each refusal once: %v", log)
	}
	w.Agents = w.Agents[:1]
	if p := Make(ctx, w, guards(5), t0); !p.Blind() {
		t.Error("with nothing to start, the plan is still blind")
	}
	w.Agents = []Agent{agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "", 1, 0), agent("b2", "builder", "", "", 2, 0)}
	w.NoList = ""
	if p := Make(ctx, w, guards(5), t0); actions(p) != "leave hub, restart b1, start b2" || p.Blind() {
		t.Errorf("read, it plans its starts: %s", actions(p))
	}
}

// truster is the Claude runtime that can be given a folder's trust, noting
// each ask and the launcher's calls so far.
type truster struct {
	spec.Runtime
	asked *[]string
	err   error
	l     *fakelauncher.Launcher
}

func (r truster) Trust(_ context.Context, home, dir string) (string, error) {
	*r.asked = append(*r.asked, home+" "+dir+" after "+strings.Join(r.l.Calls, ","))
	return "/box/acme", r.err
}

// What it costs when this fails: a first start sits at the trust dialog for
// as long as nobody looks, or a start goes on after a refused write.
func TestApplyTrustsTheFolderBeforeTheStartAndRefusesWhenItCannot(t *testing.T) {
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	var asked []string
	d := x.deps()
	d.Runtime = truster{Runtime: d.Runtime, asked: &asked, l: x.l}
	agents := []Agent{agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "", 1, 0)}
	p := Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "hub", Home: "work", Reason: "declared, not running"}, {Do: Start, Agent: "b1", Reason: "declared, not running"}}}
	res := Apply(ctx, p, agents, nil, d)
	if len(res) != 2 || res[0].Err != "" || res[1].Err != "" || len(asked) != 1 || asked[0] != "work /w/hub after " {
		t.Fatalf("results %+v, asked %v", res, asked)
	}
	if x.lines[0].Reason != "declared, not running; trusted /box/acme first" || x.lines[1].Reason != "declared, not running" {
		t.Errorf("reasons: %q, %q", x.lines[0].Reason, x.lines[1].Reason)
	}
	x.l.Calls, x.lines = nil, nil
	d.Runtime = truster{Runtime: d.Runtime.(truster).Runtime, asked: &asked, l: x.l, err: errors.New("it changed under skein 3 times")}
	res = Apply(ctx, Plan{Project: "acme", Actions: p.Actions[:1]}, agents, nil, d)
	if res[0].Err == "" || !strings.Contains(res[0].Err, "trusting its folder: it changed under skein 3 times") || len(x.l.Calls) != 0 {
		t.Errorf("a refused write: %+v, calls %v", res, x.l.Calls)
	}
}

// accepter is the Claude runtime that can have a permission mode's
// acceptance recorded, noting each ask.
type accepter struct {
	spec.Runtime
	asked *[]string
	err   error
	note  string
}

func (accepter) Unaccepted(context.Context, string, string) string { return "" }

func (r accepter) Accept(_ context.Context, home, mode string) (string, error) {
	*r.asked = append(*r.asked, home+" "+mode)
	if mode != "bypassPermissions" { // the runtime knows which modes ask for one
		return "", nil
	}
	return r.note, r.err
}

// What it costs when this fails: a first start in bypass mode sits at the
// acceptance dialog for as long as nobody looks, a start asks for a
// mode its agent does not run in, or a version skein has not read the key in
// writes silently and records nothing.
func TestApplyRecordsTheAcceptanceOnlyForAnAgentInBypassModeAndSaysWhenItCannot(t *testing.T) {
	ctx := context.Background()
	var asked []string
	// each case starts on a launcher of its own, with nothing running
	fresh := func(err error) (*applied, Deps) {
		x := &applied{l: fakelauncher.New()}
		d := x.deps()
		d.Runtime = accepter{Runtime: d.Runtime, asked: &asked, note: "bypassPermissions in work", err: err}
		return x, d
	}
	bypass, plain := agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "", 1, 0)
	bypass.Effective.Mode = "bypassPermissions"
	plain.Effective.Mode = "acceptEdits"
	agents := []Agent{bypass, plain, agent("b2", "builder", "", "", 2, 0)}
	p := Plan{Project: "acme", Actions: []Action{
		{Do: Start, Agent: "hub", Home: "work", Reason: "declared, not running"},
		{Do: Start, Agent: "b1", Home: "work", Reason: "declared, not running"},
		{Do: Start, Agent: "b2", Home: "work", Reason: "declared, not running"}}}

	x, d := fresh(nil)
	res := Apply(ctx, p, agents, nil, d)
	if len(res) != 3 || res[0].Err != "" || res[1].Err != "" || res[2].Err != "" || len(asked) != 2 || asked[0] != "work bypassPermissions" || asked[1] != "work acceptEdits" {
		t.Fatalf("results %+v, asked %v: an agent with no mode asks nothing, and the runtime answers for the rest", res, asked)
	}
	if x.lines[0].Reason != "declared, not running; accepted bypassPermissions in work first" || x.lines[1].Reason != "declared, not running" || x.lines[2].Reason != "declared, not running" {
		t.Errorf("reasons: %q, %q, %q", x.lines[0].Reason, x.lines[1].Reason, x.lines[2].Reason)
	}

	// a version whose key skein has not read: the start goes ahead, and the
	// line says it was not recorded, and why
	x, d = fresh(fmt.Errorf("Claude 2.1.400 is not a version whose acceptance key skein has read: %w", spec.ErrNotRecorded))
	res = Apply(ctx, Plan{Project: "acme", Actions: p.Actions[:1]}, agents, nil, d)
	if res[0].Err != "" || len(x.l.Calls) == 0 || !strings.Contains(x.lines[0].Reason, "bypassPermissions acceptance not recorded: Claude 2.1.400 is not a version") {
		t.Errorf("an untested version: %+v, calls %v, line %q", res, x.l.Calls, x.lines[0].Reason)
	}

	// any other failure refuses the start, as trust does
	x, d = fresh(errors.New("it changed under skein 3 times"))
	res = Apply(ctx, Plan{Project: "acme", Actions: p.Actions[:1]}, agents, nil, d)
	if res[0].Err == "" || !strings.Contains(res[0].Err, "recording its permission-mode acceptance: it changed under skein 3 times") || len(x.l.Calls) != 0 {
		t.Errorf("a refused write: %+v, calls %v", res, x.l.Calls)
	}
}

// addTruster is the Claude runtime that can have an added directory trusted,
// noting each ask and the launcher's calls so far.
type addTruster struct {
	spec.Runtime
	asked *[]string
	err   error
	l     *fakelauncher.Launcher
}

func (r addTruster) AddedTrustWrite(context.Context, string, string) (key, write string) {
	return "", ""
}

func (r addTruster) TrustAdded(_ context.Context, home, dir string) (string, error) {
	*r.asked = append(*r.asked, home+" "+dir+" after "+strings.Join(r.l.Calls, ","))
	return dir, r.err
}

// What it costs when this fails: a fresh start sits at Claude's "Adding a new
// directory" prompt for the roster's clone and the agent's scratch for as long
// as nobody looks.
func TestApplyTrustsTheDirectoriesItAddsBeforeTheStart(t *testing.T) {
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	var asked []string
	d := x.deps()
	d.Runtime = addTruster{Runtime: d.Runtime, asked: &asked, l: x.l}
	d.Spec = func(_ context.Context, a Agent) (spec.StartSpec, error) {
		return spec.StartSpec{Project: "acme", Agent: a.Name, Kind: a.Kind, Dir: "/w/" + a.Name, AddDirs: []string{"/box/fleet", "/box/scratch"}}, nil
	}
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	p := Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "hub", Home: "work", Reason: "declared, not running"}}}
	res := Apply(ctx, p, agents, nil, d)
	if len(res) != 1 || res[0].Err != "" || strings.Join(asked, "|") != "work /box/fleet after |work /box/scratch after " {
		t.Fatalf("results %+v, asked %v", res, asked)
	}
	if x.lines[0].Reason != "declared, not running; trusted /box/fleet first; trusted /box/scratch first" {
		t.Errorf("reason: %q", x.lines[0].Reason)
	}
	x.l.Calls, x.lines = nil, nil
	d.Runtime = addTruster{Runtime: d.Runtime.(addTruster).Runtime, asked: &asked, l: x.l, err: errors.New("it changed under skein 3 times")}
	res = Apply(ctx, p, agents, nil, d)
	if res[0].Err == "" || !strings.Contains(res[0].Err, "trusting its added directory /box/fleet: it changed under skein 3 times") || len(x.l.Calls) != 0 {
		t.Errorf("a refused write: %+v, calls %v", res, x.l.Calls)
	}
}

// bothTruster is the Claude runtime that can trust a start's folder and the
// directories it adds.
type bothTruster struct {
	truster
	added addTruster
}

func (r bothTruster) AddedTrustWrite(ctx context.Context, home, dir string) (key, write string) {
	return r.added.AddedTrustWrite(ctx, home, dir)
}

func (r bothTruster) TrustAdded(ctx context.Context, home, dir string) (string, error) {
	return r.added.TrustAdded(ctx, home, dir)
}

// With skein.toml's trust_folders = false (Deps.NoTrust), a start writes no
// trust, of its folder or of a directory it adds, and goes ahead as it did
// before skein wrote any: the dialog is a person's again.
//
// What it costs when this fails: a roster that turned the writes off has
// skein write into Claude's file anyway.
func TestApplyWritesNoTrustWhenTrustFoldersIsFalse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	var asked []string
	d := x.deps()
	d.Runtime = bothTruster{truster{Runtime: d.Runtime, asked: &asked, l: x.l}, addTruster{asked: &asked, l: x.l}}
	d.Spec = func(_ context.Context, a Agent) (spec.StartSpec, error) {
		return spec.StartSpec{Project: "acme", Agent: a.Name, Kind: a.Kind, Dir: "/w/" + a.Name, AddDirs: []string{"/box/fleet"}}, nil
	}
	d.NoTrust = true
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	p := Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "hub", Home: "work", Reason: "declared, not running"}}}
	res := Apply(ctx, p, agents, nil, d)
	if len(res) != 1 || res[0].Err != "" || len(asked) != 0 || len(x.l.Calls) == 0 {
		t.Fatalf("results %+v, asked %v, calls %v", res, asked, x.l.Calls)
	}
	if x.lines[0].Reason != "declared, not running" {
		t.Errorf("reason: %q", x.lines[0].Reason)
	}
	d.NoTrust = false
	x.l, x.lines = fakelauncher.New(), nil
	d.Launcher = x.l
	if res := Apply(ctx, p, agents, nil, d); res[0].Err != "" || len(asked) != 2 {
		t.Errorf("trust_folders left out trusts both: %+v, asked %v", res, asked)
	}
}

// A dry run whose --apply starts the Engine, which keeps the ledger, plans
// each start as waiting for it: never refused for a ledger it has not read
// yet, never counted as a start. Without the Engine to come, the unread
// ledger refuses each start.
//
// What it costs when this fails: a dry up on a machine whose Engine is down
// says builder is refused, or would start, where --apply checks it only
// once the Engine answers.
func TestADryRunsStartWaitsForTheEngineThatKeepsTheLedger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := World{Project: "acme", Agents: []Agent{agent("b1", "builder", "", "", 1, 0)}, NoLedger: "skein-engine does not answer on its socket"}
	if p := Make(ctx, w, guards(5), t0); actions(p) != "refused b1" || p.Actions[0].Reason != "the ledger is unread: skein-engine does not answer on its socket" {
		t.Errorf("no Engine to come: %s %+v", actions(p), p.Actions)
	}
	w.LedgerLater = true
	p := Make(ctx, w, guards(5), t0)
	if actions(p) != "wait b1" || p.Count(Start) != 0 || p.Actions[0].Code != ending.Code(ending.Refused) || !strings.Contains(p.Actions[0].Reason, "checked once the Engine answers") {
		t.Errorf("the Engine to come: %s %+v", actions(p), p.Actions)
	}
}

// An agent whose last session id can't be read, with no binding to name
// one, is refused, never started fresh, and --fresh starts it fresh as
// asked.
//
// What it costs when this fails: a start with the Engine's launch row
// unread mints a new session and drops the conversation the agent would
// have resumed.
func TestAStartWhoseLastSessionIsUnreadIsNotFresh(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := World{Project: "acme", Agents: []Agent{agent("b1", "builder", "", "", 1, 0)},
		Observed: map[string]Observed{"b1": {SessionUnread: "skein-engine does not answer on its socket"}}}
	if p := Make(ctx, w, guards(5), t0); actions(p) != "refused b1" || p.Actions[0].Reason != "its last session is unread, so it is not started fresh: skein-engine does not answer on its socket" {
		t.Errorf("an unread session: %s %+v", actions(p), p.Actions)
	}
	w.Agents[0].Fresh = true
	if p := Make(ctx, w, guards(5), t0); actions(p) != "start b1" {
		t.Errorf("--fresh: %s %+v", actions(p), p.Actions)
	}
}
