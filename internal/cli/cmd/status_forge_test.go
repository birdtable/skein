package cmd

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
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
func (l *loopingCLI) Run(context.Context, []string) (int, error) {
	l.ran++
	return 0, nil
}

// TestStatusNamesAnAgentLoopingOnOneGet is #3586's first gate: an agent
// that calls one gh api GET again and again, through the shim, is seen by
// name in status's lines as soon as status reads, each call counted, and a
// person's calls are not (Ask 1).
//
// What it costs when this fails: one agent's poll loop drains the forge's
// shared quota unseen, and finding it takes two hubs an hour of ps.
func TestStatusNamesAnAgentLoopingOnOneGet(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	cli := &loopingCLI{}
	deps := forgecalls.Deps{Dirs: d, CLI: cli}
	args := []string{"api", "repos/acme/app/actions/runs/1"}
	for range 5 {
		if _, err := forgecalls.Run(context.Background(), deps, forgecalls.Caller{Project: "looper", Agent: "builder-2"}, args); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := forgecalls.Run(context.Background(), deps, forgecalls.Caller{}, args); err != nil {
		t.Fatal(err)
	}
	spent, unread := readForge(context.Background(), forgecalls.Deps{Dirs: d, Open: ownIndex}, "looper")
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

// TestALoopingAgentIsCachedThenRefusedPastItsShare is #3586's gate for Asks
// 2 and 3, the ticket's Test line whole: an agent looping on one gh api GET
// is named by status, every call it runs asks the program to keep the
// answer for [forge] cache, so the calls after the first are read from that
// cache, and its call past its share of the hour is refused with a reason
// naming the share, a guard.decision line in the spool, and not run.
//
// What it costs when this fails: a poll loop spends a call of the quota
// every fleet shares on every turn, past any bound, unseen.
func TestALoopingAgentIsCachedThenRefusedPastItsShare(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	cli := &loopingCLI{}
	var warn bytes.Buffer
	deps := forgecalls.Deps{Dirs: d, CLI: cli, Warn: &warn, Open: ownIndex, Rule: &forgecalls.Rule{Share: 3, Cache: time.Minute}}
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
	spent, unread := readForge(context.Background(), forgecalls.Deps{Dirs: d, Open: ownIndex}, "sharer")
	if unread != "" || len(spent) != 1 || spent[0] != (ForgeSpender{Agent: "builder-2", REST: 3}) {
		t.Fatalf("spenders = %+v (%s), want builder-2 with its 3 calls", spent, unread)
	}
	if n := decisions(t, d, "sharer"); n != 1 {
		t.Errorf("guard.decision lines = %d, want the refusal's one", n)
	}
}

// ownIndex is the index under d's state folder, a test's own: the
// package's shared one (main_test.go) has its lock taken by any other test
// writing it, and a round meeting a held lock writes nothing, so a forge
// test reading through it read nothing at load 142 (#3586).
func ownIndex(d paths.Dirs) (*index.Index, error) {
	dir, err := index.Dir(d)
	if err != nil {
		return nil, err
	}
	return index.Open(context.Background(), dir, index.Options{Format: transcript.CheckpointVersion})
}

// joinInts is ns as 0,0,1.
func joinInts(ns []int) string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = strconv.Itoa(n)
	}
	return strings.Join(out, ",")
}

// decisions is how many guard.decision lines project's spool holds.
func decisions(t *testing.T, d paths.Dirs, project string) int {
	t.Helper()
	dir, err := spool.Dir(d, project)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		lines, _, err := spool.ReadFrom(f, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range lines {
			if e, err := l.Event(); err == nil && e.Kind == spool.GuardDecision && e.Agent == "builder-2" {
				n++
			}
		}
	}
	return n
}
