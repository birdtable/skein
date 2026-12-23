package forgecalls_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeCLI is the forge's program: every call reaches its REST API, and
// runs exit with code.
type fakeCLI struct {
	code  int
	ran   [][]string
	watch bool
	local bool
	// create is a call that makes something.
	create bool
	// tries are what each run of a create that is one request gives, in turn; none
	// is a create that is not one. ins and limits are what each was given.
	tries  []spec.ForgeTry
	ins    []string
	limits []time.Duration
}

func (f *fakeCLI) Try(_ context.Context, args []string, in []byte, limit time.Duration) (spec.ForgeTry, error) {
	f.ran, f.ins, f.limits = append(f.ran, args), append(f.ins, string(in)), append(f.limits, limit)
	return f.tries[len(f.ins)-1], nil
}

func (f *fakeCLI) Of([]string) spec.ForgeCall {
	return spec.ForgeCall{API: spec.ForgeREST, Watch: f.watch, Local: f.local, Write: f.create, Create: f.create, Once: f.create && f.tries != nil, Stdin: f.tries != nil}
}

func (f *fakeCLI) Link(string) error { return nil }

func (f *fakeCLI) Cached(args []string, _ time.Duration) []string { return args }

func (f *fakeCLI) Run(_ context.Context, args []string) (int, error) {
	f.ran = append(f.ran, args)
	return f.code, nil
}

// TestAnAgentsCallIsCountedThenRun: an agent's call is a forge.call line
// in its project's spool, naming the agent and the API, and then the real
// program runs with the agent's arguments and its exit status is the
// shim's; a person's call runs and is not counted.
//
// What it costs when this fails: the meter misses the calls it is for, or
// changes what the agent's gh answered.
func TestAnAgentsCallIsCountedThenRun(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	var got []spec.SpoolEvent
	cli := &fakeCLI{code: 4}
	d := forgecalls.Deps{CLI: cli, Now: func() time.Time { return t0 },
		Append: func(_ context.Context, _ paths.Dirs, e spec.SpoolEvent) error { got = append(got, e); return nil }}
	args := []string{"api", "repos/acme/app/issues/1"}
	code, err := forgecalls.Run(context.Background(), d, forgecalls.Caller{Project: "acme", Agent: "builder-2"}, args)
	if err != nil || code != 4 {
		t.Fatalf("Run = %d, %v, want the program's 4", code, err)
	}
	if len(got) != 1 {
		t.Fatalf("lines = %+v, want one", got)
	}
	e := got[0]
	if e.Project != "acme" || e.Agent != "builder-2" || e.Kind != event.ForgeCall || e.Src != event.SrcForge ||
		e.Str(event.KeyForgeAPI) != spec.ForgeREST || !e.TS.Equal(t0) {
		t.Errorf("the line = %+v", e)
	}
	if len(cli.ran) != 1 || strings.Join(cli.ran[0], " ") != strings.Join(args, " ") {
		t.Errorf("ran %q, want %q", cli.ran, args)
	}
	got = nil
	if code, err := forgecalls.Run(context.Background(), d, forgecalls.Caller{}, args); err != nil || code != 4 || len(got) != 0 {
		t.Errorf("a person's call: %d, %v, %d lines; want it run and not counted", code, err, len(got))
	}
}

// TestTheShimFailsOpen is R9's gate for the shim: a call whose line skein
// cannot write still runs, with the program's exit status, and the shim
// says on stderr what it did not count.
//
// What it costs when this fails: every gh call of every agent stops while
// skein's state folder is unwell, and the whole fleet with it.
func TestTheShimFailsOpen(t *testing.T) {
	t.Parallel()
	cli := &fakeCLI{code: 0}
	var warn bytes.Buffer
	d := forgecalls.Deps{CLI: cli, Warn: &warn,
		Append: func(context.Context, paths.Dirs, spec.SpoolEvent) error {
			return errors.New("the state folder is read-only")
		}}
	code, err := forgecalls.Run(context.Background(), d, forgecalls.Caller{Project: "acme", Agent: "builder-2"}, []string{"pr", "view", "1"})
	if err != nil || code != 0 || len(cli.ran) != 1 {
		t.Fatalf("Run = %d, %v, ran %d; want the call run", code, err, len(cli.ran))
	}
	if !strings.Contains(warn.String(), "not counted") || !strings.Contains(warn.String(), "read-only") {
		t.Errorf("stderr = %q, want what was not counted and why", warn.String())
	}
}

// TestAWatchIsRefusedForEveryCaller is Ask 4's gate: a call that watches is
// refused and not run whoever makes it, since the shim is on no PATH but a
// session's skein started, a lent seat's among them; an agent's refusal is
// a guard.decision line in its project's spool, naming the guard.
//
// What it costs when this fails: one watch spends the quota every fleet on
// the machine shares, as one did on 29 Nov.
func TestAWatchIsRefusedForEveryCaller(t *testing.T) {
	t.Parallel()
	var got []spec.SpoolEvent
	var warn bytes.Buffer
	cli := &fakeCLI{watch: true}
	d := forgecalls.Deps{CLI: cli, Warn: &warn, Rule: &forgecalls.Rule{},
		Append: func(_ context.Context, _ paths.Dirs, e spec.SpoolEvent) error { got = append(got, e); return nil }}
	for _, who := range []forgecalls.Caller{{Project: "acme", Agent: "builder-2"}, {}} {
		if code, err := forgecalls.Run(context.Background(), d, who, []string{"run", "watch", "1"}); err != nil || code != 1 {
			t.Errorf("%+v: Run = %d, %v, want 1", who, code, err)
		}
	}
	if len(cli.ran) != 0 {
		t.Errorf("ran %q, want nothing", cli.ran)
	}
	if len(got) != 1 || got[0].Kind != event.GuardDecision || got[0].Agent != "builder-2" || got[0].Str("guard") != "forge-poll" || got[0].Str("decision") != "deny" {
		t.Errorf("lines = %+v, want the agent's one guard.decision", got)
	}
	if strings.Count(warn.String(), "refused") != 2 {
		t.Errorf("stderr = %q, want each refusal said", warn.String())
	}
}

// TestACallThatAsksTheForgeNothingIsNeverCountedOrRefused: a token or
// credential read runs for an agent past its share, and leaves no line.
//
// What it costs when this fails: an agent past its share loses its
// sign-in, gh auth token answering empty.
func TestACallThatAsksTheForgeNothingIsNeverCountedOrRefused(t *testing.T) {
	t.Parallel()
	cli := &fakeCLI{local: true}
	var warn bytes.Buffer
	d := forgecalls.Deps{CLI: cli, Warn: &warn, Rule: &forgecalls.Rule{Share: 1},
		Append: func(_ context.Context, _ paths.Dirs, e spec.SpoolEvent) error {
			t.Errorf("a line was written: %+v", e)
			return nil
		},
		Calls: events{err: errors.New("the count was read")}}
	code, err := forgecalls.Run(context.Background(), d, forgecalls.Caller{Project: "acme", Agent: "builder-2"}, []string{"auth", "token"})
	if err != nil || code != 0 || len(cli.ran) != 1 || warn.Len() != 0 {
		t.Errorf("Run = %d, %v, ran %d, stderr %q; want it run and nothing said", code, err, len(cli.ran), warn.String())
	}
}

// TestAnUnreadShareRunsTheCall is R9 for the bound: a share whose count
// cannot be read, the events unread, runs the call and says the share was
// not checked; only a watch is refused without a count.
//
// What it costs when this fails: a sick record stops every agent's gh.
func TestAnUnreadShareRunsTheCall(t *testing.T) {
	t.Parallel()
	cli := &fakeCLI{code: 0}
	var warn bytes.Buffer
	d := forgecalls.Deps{CLI: cli, Warn: &warn, Rule: &forgecalls.Rule{Share: 1},
		Append: func(context.Context, paths.Dirs, spec.SpoolEvent) error { return nil },
		Calls:  events{err: errors.New("the record is busy")}}
	code, err := forgecalls.Run(context.Background(), d, forgecalls.Caller{Project: "acme", Agent: "builder-2"}, []string{"api", "user"})
	if err != nil || code != 0 || len(cli.ran) != 1 {
		t.Fatalf("Run = %d, %v, ran %d; want the call run", code, err, len(cli.ran))
	}
	if !strings.Contains(warn.String(), "not checked") || !strings.Contains(warn.String(), "busy") {
		t.Errorf("stderr = %q, want the share not checked and why", warn.String())
	}
}

// machineToml is machine.toml's [forge] as RuleOf reads it.
type machineToml struct{ share int }

func (m machineToml) ForgeShare() int           { return m.share }
func (m machineToml) ForgeCache() time.Duration { return time.Minute }

// TestAnUnreadMachineTomlRunsTheCallUnchecked is R9 for the rule: a
// machine.toml that cannot be read is no share, so a call goes ahead with
// the default cache and the shim says the share was not checked.
//
// What it costs when this fails: a typo in machine.toml stops every agent's
// gh, or lets it past the share unseen.
func TestAnUnreadMachineTomlRunsTheCallUnchecked(t *testing.T) {
	t.Parallel()
	if r := forgecalls.RuleOf(machineToml{share: 9}, nil); r.Share != 9 || r.Cache != time.Minute || r.Unread != nil {
		t.Errorf("a read machine.toml: %+v", r)
	}
	r := forgecalls.RuleOf(machineToml{share: 9}, errors.New("forge.share is -1"))
	if r.Share != 0 || r.Cache != time.Minute || r.Unread == nil {
		t.Fatalf("an unread machine.toml: %+v, want no share, the cache, and why", r)
	}
	cli := &fakeCLI{}
	var warn bytes.Buffer
	d := forgecalls.Deps{CLI: cli, Warn: &warn, Rule: r, Append: func(context.Context, paths.Dirs, spec.SpoolEvent) error { return nil }}
	if code, err := forgecalls.Run(context.Background(), d, forgecalls.Caller{Project: "acme", Agent: "builder-2"}, []string{"api", "user"}); err != nil || code != 0 || len(cli.ran) != 1 {
		t.Errorf("Run = %d, %v, ran %d; want the call run", code, err, len(cli.ran))
	}
	if !strings.Contains(warn.String(), "not checked: forge.share is -1") {
		t.Errorf("stderr = %q", warn.String())
	}
}
