package watch

import (
	"context"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// ledgerLines keeps the ledger lines a round writes.
type ledgerLines struct{ got []spec.LedgerEntry }

func (l *ledgerLines) AppendLedger(_ context.Context, _ string, e spec.LedgerEntry) error {
	l.got = append(l.got, e)
	return nil
}

// The round that finds an item at warn_at of its per_item posts one note to
// the agent's lead naming the item, its spend and the budget, and writes one
// budget.warned line; the next round posts none and writes none, though the
// item is still past, and so does a round that read nothing and the round
// after it. An item with no budget, an unread spend, an agent skein did not
// start (none) and an agent whose lead is the operator post none. No route
// of [notify] carries it to a person, though one pushes every info.
//
// What it costs when this fails: a lead is told of a big ticket every round
// until it closes, or never, or the operator is woken by a ticket's size.
func TestBudgetNotice(t *testing.T) {
	t.Parallel()
	now := t0.Add(time.Hour)
	push := &nfake.Fake{}
	var posted []spec.InboxNote
	var to []string
	led := &ledgerLines{}
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now }, Notifier: push, Ledger: led,
		Notify: &formation.Notify{Routes: []formation.NotifyRoute{{Kinds: []string{formation.NoticeInfo, formation.NoticeAsk}, To: formation.ToOperator, Channels: []string{formation.ChannelPush}}}},
		Post: func(_ context.Context, _ paths.Dirs, _, agent string, n spec.InboxNote) error {
			posted, to = append(posted, n), append(to, agent)
			return nil
		}}
	items := []ItemSpend{
		{Agent: "builder-2", Lead: "shop-lead", Item: "acme/shop#4", Tokens: 410_000, Budget: 500_000, WarnAt: 80, Verdict: "warn"},
		{Agent: "builder-3", Lead: "shop-lead", Item: "acme/shop#5", Tokens: 900_000, Verdict: "ok"},
		{Agent: "builder-4", Lead: "shop-lead", Item: "acme/shop#6", Tokens: 450_000, Budget: 500_000, WarnAt: 80, Verdict: "unread"},
		{Agent: "stray", Lead: "shop-lead", Item: "acme/shop#7", Tokens: 450_000, Budget: 500_000, WarnAt: 80, Verdict: "none"},
		{Agent: "hub", Lead: formation.Operator, Item: "acme/hq#1", Tokens: 450_000, Budget: 500_000, WarnAt: 80, Verdict: "past"},
	}
	for round, found := range [][]Finding{AssessBudgets(items), AssessBudgets(items), nil, AssessBudgets(items)} {
		if _, err := Round(context.Background(), "acme", found, d); err != nil {
			t.Fatalf("round %d: %v", round+1, err)
		}
	}
	if len(posted) != 1 || to[0] != "shop-lead" || len(push.Sent) != 0 {
		t.Fatalf("posted %d to %v, pushed %d; want one note to shop-lead and no push", len(posted), to, len(push.Sent))
	}
	for _, want := range []string{"acme/shop#4", "410000 tokens", "500000 item budget", "82%"} {
		if !strings.Contains(posted[0].Text, want) {
			t.Errorf("the note %q names no %q", posted[0].Text, want)
		}
	}
	if len(led.got) != 1 || led.got[0].Action != "budget.warned" || led.got[0].Agent != "builder-2" || led.got[0].Ticket != "acme/shop#4" {
		t.Errorf("ledger lines %+v; want one budget.warned for builder-2's acme/shop#4", led.got)
	}
}
