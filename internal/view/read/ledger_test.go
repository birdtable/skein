package read_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Claude's own list reads and holds none of acme's sessions, as after a
// reboot or a stop. skein agent reads the ledger for each agent no live
// session speaks for, and the view reads the same: the hub skein
// started and closed has exited, the lead it started and nothing closed
// stopped unexpectedly, the builder with transcripts and no ledger line is
// unknown, never idle, and the builder with neither was never
// started.
//
// What it costs when this fails: the view's every agent reads unknown
// where skein agent names how each ended.
func TestTheViewReadsTheLedgerAsStatusDoes(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	at := readtest.Now.Add(-time.Hour)
	for _, l := range []ledger.Line{
		{Project: "acme", Agent: "hub", Action: ledger.Started, At: at},
		{Project: "acme", Agent: "shop-lead", Action: ledger.Started, At: at},
		{Project: "acme", Agent: "hub", Action: ledger.Closed, At: at.Add(time.Minute)},
		{Project: "tidy", Agent: "builder-3", Action: ledger.Started, At: at},
	} {
		if err := ledger.Append(cfg.Dirs, l); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Shown = readtest.Paned("shop-lead", &spec.ShownPane{Pane: spec.PaneGone, Exit: new(1), Started: at})
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a := agents(t, s)
	for name, want := range map[string]string{"hub": "exited", "shop-lead": "stopped unexpectedly", "builder-2": "unknown", "builder-3": "not started"} {
		if got := a[name].State; got != want {
			t.Errorf("%s: %q (%s), want %q", name, got, a[name].Why, want)
		}
	}
	if a["builder-2"].Why == "" {
		t.Error("builder-2 is unknown and says not why")
	}
}

// The lead the ledger says stopped unexpectedly has no live record to say
// since when. A crash is the agent's state, and no one can answer it from
// the list, so it is no need (state.NeedFor); and the home never serves the
// zero time, which the page drew as 1 Jan 00:17.
//
// What it costs when this fails: Needs you fills with what no one can act
// on, and a time from the year 1.
func TestAStoppedAgentIsNoNeedAndNoZeroTime(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	cfg.Shown = readtest.Paned("shop-lead", &spec.ShownPane{Pane: spec.PaneGone, Exit: new(1), Started: readtest.Now.Add(-time.Hour)})
	if err := ledger.Append(cfg.Dirs, ledger.Line{Project: "acme", Agent: "shop-lead", Action: ledger.Started, At: readtest.Now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	h, err := read.New(cfg).Home(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h.Projects[0].Failed != 1 {
		t.Errorf("the stopped lead is not counted as failed: %+v", h.Projects[0])
	}
	if p := h.Projects[0]; p.Queued == nil || p.Off == nil || p.Unread == nil || *p.Off == 0 || p.Running+p.Failed+*p.Queued+*p.Off+*p.Unread != p.Total {
		t.Errorf("an agent is in no count or in two: %+v", p)
	}
	if len(h.NeedsYou) != 0 {
		t.Errorf("needs you holds what no one can act on: %+v", h.NeedsYou)
	}
	b, _ := json.Marshal(h)
	if strings.Contains(string(b), "0001-01-01") {
		t.Errorf("the home serves the zero time:\n%s", b)
	}
}

// A start an account's limit holds back is queued, and the agent says so
// in the plan's words with the reset's time, and since its hold's first
// queue line; the page marks it once, on the Accounts button. A start held by anything else is queued with its
// reason and no mark. Neither is a need: no one can lift a limit or make
// room by answering (state.NeedFor).
//
// What it costs when this fails: a queued agent reads not started or
// stopped, with nothing saying it waits for 14:40, or Needs you asks the
// operator for what no one can do.
func TestAStartALimitHoldsSaysUntilWhenAndIsNoNeed(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	at := readtest.Now.Add(-10 * time.Minute)
	for _, l := range []ledger.Line{
		{Project: "acme", Agent: "builder-2", Action: ledger.Queued, At: at, Reason: "limit, until 14:40 today (5-hour window resets): claude:work is at 100% of its 5-hour limit, and every account is at or above account_reserve, 95%"},
		{Project: "acme", Agent: "shop-lead", Action: ledger.Queued, At: at, Reason: "the cap: 12 of 12 running"},
		{Project: "acme", Agent: "hub", Action: ledger.Queued, At: at, Reason: "the cap: 12 of 12 running"},
		{Project: "acme", Agent: "hub", Action: ledger.Started, At: at.Add(time.Minute)},
		{Project: "acme", Agent: "shop-lead", Action: ledger.Queued, At: at.Add(5 * time.Minute), Reason: "the cap: 12 of 12 running"},
	} {
		if err := ledger.Append(cfg.Dirs, l); err != nil {
			t.Fatal(err)
		}
	}
	r := read.New(cfg)
	s, err := r.Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a := agents(t, s)
	if b := a["builder-2"]; b.State != "queued" || b.Why != "queued until 14:40 today (5-hour window resets): claude:work is at 100% of its 5-hour limit" || !b.HeldByLimit {
		t.Errorf("builder-2: %s (%s) held by a limit %v", b.State, b.Why, b.HeldByLimit)
	}
	if l := a["shop-lead"]; l.State != "queued" || l.Why != "queued: the cap: 12 of 12 running" || l.HeldByLimit {
		t.Errorf("shop-lead: %s (%s) held by a limit %v", l.State, l.Why, l.HeldByLimit)
	}
	// the List's For: since the hold began, not since the plan that last repeated it
	if l := a["shop-lead"]; l.Since == nil || !l.Since.Equal(at) {
		t.Errorf("shop-lead queued at %v reads since %v", at, l.Since)
	}
	if h := a["hub"]; h.State == "queued" {
		t.Errorf("hub was started after its hold, and reads queued: %s", h.Why)
	}
	h, err := r.Home(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range h.NeedsYou {
		if n.Agent == "builder-2" || n.Agent == "shop-lead" {
			t.Errorf("a queued start is a need: %+v", n)
		}
	}
}

// An agent a person's skein agent stop holds down is held by you, never paused:
// paused is only ever the project's phase.
func TestAnAgentAStopHoldsIsHeldByYouNeverPaused(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	if err := plan.HoldsAt(cfg.Dirs.State, "acme").HoldStopped(t.Context(), []string{"builder-2"}, "stop", readtest.Now); err != nil {
		t.Fatal(err)
	}
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for n, a := range agents(t, s) {
		if a.State == "paused" {
			t.Errorf("%s reads paused", n)
		}
		if held := a.State == string(contract.Held); held != (n == "builder-2") {
			t.Errorf("%s: %s (%s)", n, a.State, a.Why)
		}
		if n == "builder-2" && !strings.HasPrefix(a.Why, "stopped with skein agent stop;") {
			t.Errorf("builder-2 does not say who held it: %q", a.Why)
		}
	}
}

// A park or an idle stand-down holds an agent only until its next start
// wakes it: neither is a person's stop, so neither reads held by you.
func TestAParkedOrAsleepAgentIsNotHeldByYou(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	holds := plan.HoldsAt(cfg.Dirs.State, "acme")
	if err := holds.HoldParked(t.Context(), "builder-2", "operator", "", readtest.Now); err != nil {
		t.Fatal(err)
	}
	if err := holds.HoldAsleep(t.Context(), "shop-lead", readtest.Now); err != nil {
		t.Fatal(err)
	}
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for n, a := range agents(t, s) {
		if a.State == string(contract.Held) {
			t.Errorf("%s reads held by you: %s", n, a.Why)
		}
	}
}

// wholeReads is the ledger's port that counts who asks it for every line.
type wholeReads struct {
	ledger.Port
	whole *int
}

func (w wholeReads) LedgerLines(project string) ([]spec.LedgerLine, int, error) {
	*w.whole++
	return w.Port.LedgerLines(project)
}

// An agent's page, its fleet's and the home ask the ledger for the lines
// they read, never for all of it: skein agent show, skein fleet list and the
// app are filled from here, and each asked skein-engine for the whole.
//
// What it costs when this fails: each look at an agent has skein-engine hold
// three copies of the fleet's whole history, about 94 MB of a month's, and
// its memory stays that high.
func TestAPageNeverAsksForTheWholeLedger(t *testing.T) { //nolint:paralleltest // serial: it wires the binary's ledger port
	cfg := readtest.Config(t)
	if err := ledger.Append(cfg.Dirs, ledger.Line{Project: "acme", Agent: "hub", Action: ledger.Started, At: readtest.Now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	whole := 0
	t.Cleanup(spec.RegisterLedger(func(state string) spec.LedgerAppender {
		return wholeReads{ledger.Port{Dirs: paths.Dirs{State: state}}, &whole}
	}))
	r := read.New(cfg)
	_, snapErr := r.Snapshot(t.Context(), "acme", time.Time{})
	_, agentErr := r.Agent(t.Context(), "acme", "hub", read.Window{})
	_, homeErr := r.Home(t.Context())
	if err := errors.Join(snapErr, agentErr, homeErr); err != nil {
		t.Fatal(err)
	}
	if whole != 0 {
		t.Errorf("the pages asked for the whole ledger %d times, want none", whole)
	}
}
