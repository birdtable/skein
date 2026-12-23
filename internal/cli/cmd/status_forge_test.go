package cmd

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// loopingCLI is the forge's program as a poll loop calls it: one REST
// read, the same each time, which exits 0; ttls are the cache each run was
// asked to keep its answer for.
type loopingCLI struct {
	ran  int
	ttls []time.Duration
}

func (l *loopingCLI) Of([]string) spec.ForgeCall { return spec.ForgeCall{API: spec.ForgeREST} }
func (l *loopingCLI) Link(string) error          { return nil }
func (l *loopingCLI) Cached(args []string, ttl time.Duration) []string {
	l.ttls = append(l.ttls, ttl)
	return args
}
func (l *loopingCLI) Try(ctx context.Context, args []string, _ []byte, _ time.Duration) (spec.ForgeTry, error) {
	code, err := l.Run(ctx, args)
	return spec.ForgeTry{Code: code}, err
}
func (l *loopingCLI) Run(context.Context, []string) (int, error) {
	l.ran++
	return 0, nil
}

// forgeRecord is the events the shim writes, read back as the Engine's rows
// of them are.
type forgeRecord struct{ events []spec.SpoolEvent }

func (r *forgeRecord) add(_ context.Context, _ paths.Dirs, e spec.SpoolEvent) error {
	if e.TS.IsZero() {
		e.TS = time.Now()
	}
	r.events = append(r.events, e)
	return nil
}

func (r *forgeRecord) OfKind(project, _ string, _, _ time.Time) (spec.SpoolRead, error) {
	var out spec.SpoolRead
	for _, e := range r.events {
		if e.Project == project {
			out.Events = append(out.Events, e)
		}
	}
	return out, nil
}

// decisions is how many guard.decision events of project's builder-2 r holds.
func (r *forgeRecord) decisions(project string) int {
	n := 0
	for _, e := range r.events {
		if e.Project == project && e.Kind == event.GuardDecision && e.Agent == "builder-2" {
			n++
		}
	}
	return n
}

// TestStatusNamesAnAgentLoopingOnOneGet is the forge shim's first gate: an agent
// that calls one gh api GET again and again, through the shim, is seen by
// name in status's lines as soon as status reads, each call counted, and a
// person's calls are not (Ask 1).
//
// What it costs when this fails: one agent's poll loop drains the forge's
// shared quota unseen, and finding it takes two hubs an hour of ps.
func TestStatusNamesAnAgentLoopingOnOneGet(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	cli, rec := &loopingCLI{}, &forgeRecord{}
	deps := forgecalls.Deps{Dirs: d, CLI: cli, Append: rec.add, Calls: rec}
	args := []string{"api", "repos/acme/app/actions/runs/1"}
	for range 5 {
		if _, err := forgecalls.Run(context.Background(), deps, forgecalls.Caller{Project: "looper", Agent: "builder-2"}, args); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := forgecalls.Run(context.Background(), deps, forgecalls.Caller{}, args); err != nil {
		t.Fatal(err)
	}
	spent, unread := readForge(forgecalls.Deps{Dirs: d, Calls: rec}, "looper")
	if unread != "" {
		t.Fatalf("unread: %s", unread)
	}
	if len(spent) != 1 || spent[0] != (ForgeSpender{Agent: "builder-2", REST: 5}) {
		t.Fatalf("spenders = %+v, want builder-2 with its 5 REST calls", spent)
	}
	lines := forgeLines(spent)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "builder-2: 5 forge calls in the last hour") {
		t.Errorf("status's lines = %q", lines)
	}
	if cli.ran != 6 {
		t.Errorf("the program ran %d times, want every call, 6", cli.ran)
	}
}

// TestALoopingAgentIsCachedThenRefusedPastItsShare is the forge shim's
// gate for its cache and its share: an agent looping on one gh api GET
// is named by status, every call it runs asks the program to keep the
// answer for [forge] cache, so the calls after the first are read from that
// cache, and its call past its share of the hour is refused with a reason
// naming the share, a guard.decision event, and not run.
//
// What it costs when this fails: a poll loop spends a call of the quota
// every fleet shares on every turn, past any bound, unseen.
func TestALoopingAgentIsCachedThenRefusedPastItsShare(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	cli, rec := &loopingCLI{}, &forgeRecord{}
	var warn bytes.Buffer
	deps := forgecalls.Deps{Dirs: d, CLI: cli, Warn: &warn, Append: rec.add, Calls: rec, Rule: &forgecalls.Rule{Share: 3, Cache: time.Minute}}
	who, args := forgecalls.Caller{Project: "sharer", Agent: "builder-2"}, []string{"api", "repos/acme/app/actions/runs/1"}
	codes := make([]int, 0, 4)
	for range 4 {
		code, err := forgecalls.Run(context.Background(), deps, who, args)
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, code)
	}
	if joinInts(codes) != "0,0,0,1" {
		t.Errorf("exit codes = %v, want three runs and the fourth refused", codes)
	}
	if cli.ran != 3 || len(cli.ttls) != 3 || cli.ttls[0] != time.Minute || cli.ttls[2] != time.Minute {
		t.Errorf("ran %d, cache asked %v; want 3 runs, each kept a minute", cli.ran, cli.ttls)
	}
	if !strings.Contains(warn.String(), "refused") || !strings.Contains(warn.String(), "[forge] share in machine.toml is 3") {
		t.Errorf("stderr = %q, want the refusal naming the share", warn.String())
	}
	spent, unread := readForge(forgecalls.Deps{Dirs: d, Calls: rec}, "sharer")
	if unread != "" || len(spent) != 1 || spent[0] != (ForgeSpender{Agent: "builder-2", REST: 3}) {
		t.Fatalf("spenders = %+v (%s), want builder-2 with its 3 calls", spent, unread)
	}
	if n := rec.decisions("sharer"); n != 1 {
		t.Errorf("guard.decision events = %d, want the refusal's one", n)
	}
}

// TestStatusSaysWhoIsPastItsShare: an agent at its share is named with the
// share and when its next call goes through; one under it is not.
//
// What it costs when this fails: an agent that lost gh is seen only in its
// own stderr.
func TestStatusSaysWhoIsPastItsShare(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 4, 11, 30, 0, time.Local)
	rec := &forgeRecord{}
	for i, agent := range []string{"builder", "builder", "fixer"} {
		rec.events = append(rec.events, spec.SpoolEvent{Project: "acme", Agent: agent, Kind: event.ForgeCall, Src: event.SrcForge,
			TS: at.Add(time.Duration(i) * time.Second), Data: map[string]any{event.KeyForgeAPI: spec.ForgeREST}})
	}
	deps := forgecalls.Deps{Calls: rec, Now: func() time.Time { return at.Add(time.Minute) }}
	lines, unread := pastShareLines(deps, "acme", &forgecalls.Rule{Share: 2})
	want := "builder: past its share of GitHub calls, 2 an hour; next one at 05:12"
	if unread != "" || len(lines) != 1 || lines[0] != want {
		t.Errorf("lines = %q (%s), want %q", lines, unread, want)
	}
}

// joinInts is ns as 0,0,1.
func joinInts(ns []int) string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = strconv.Itoa(n)
	}
	return strings.Join(out, ",")
}
