package watch

import (
	"context"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/domain/notice"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asked is a recorded question's guard.decision line, as the ask hook writes
// it, by agent at at.
func asked(agent string, at time.Time, q string) spec.SpoolEvent {
	return spec.SpoolEvent{TS: at, Agent: agent, Kind: spec.SpoolGuardDecision,
		Data: map[string]any{"guard": spec.GuardAskName, "decision": spec.GuardRecord, spec.KeyQuestion: q}}
}

// A question the ask guard recorded in an unattended state is told once:
// to the asker's lead, with the line that decides it, and kept as a record.
// The hub, which reports to no one, has its route to a lead passed over,
// with no error, and its question is still kept. While unattended the step
// to a person is cut and nothing is pushed, unless the state's tell lists
// asks; and a round whose events no longer hold the question keeps its rows
// open, so nothing is told again. Another guard's line, or an allow, is no
// question.
//
// What it costs when this fails: the operator is woken at night by a
// question the roster said to keep, the hub's question is lost because it
// has no lead, or a lead is told the same question every round.
func TestARecordedQuestionIsKeptAndToldToItsLeadNotAPerson(t *testing.T) {
	t.Parallel()
	now := t0.Add(5 * time.Minute)
	events := []spec.SpoolEvent{
		asked("shop-lead", t0, "Cut v0.4 tonight?"),
		asked("hub", t0.Add(time.Minute), "Pause the fleet for the migration?"),
		{TS: t0, Agent: "shop-lead", Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": spec.GuardAskName, "decision": "allow"}},
		{TS: t0, Agent: "shop-lead", Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": "gate", "decision": spec.GuardRecord}},
	}
	lead := Agent{Name: "shop-lead", Parent: "hub"}
	hub := Agent{Name: "hub", Parent: formation.Operator}
	found := append(questionFindings(lead, events), questionFindings(hub, events)...)
	if len(found) != 2 || found[0].Lead != "hub" || found[1].Lead != "" || !found[0].Operator ||
		found[0].Line(now) != "shop-lead asked a person and went on: Cut v0.4 tonight?" {
		t.Fatalf("the findings: %+v", found)
	}

	routes := &formation.Notify{Routes: []formation.NotifyRoute{
		{Kinds: []string{formation.NoticeAsk}, To: formation.ToLead, Channels: []string{formation.ChannelInbox}, Escalate: "10m"},
		{Kinds: []string{formation.NoticeAsk}, To: formation.ToOperator, Channels: []string{formation.ChannelPush}},
	}}
	push := &nfake.Fake{}
	var posted []spec.InboxNote
	var to []string
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now }, Notifier: push,
		Notify: routes, Unattended: true,
		Post: func(_ context.Context, _ paths.Dirs, _, agent string, n spec.InboxNote) error {
			posted, to = append(posted, n), append(to, agent)
			return nil
		}}
	var first int
	for round, f := range [][]Finding{found, found, nil} {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatalf("round %d: %v", round+1, err)
		}
		if round == 0 {
			first = len(posted)
		}
	}
	if first == 0 || len(posted) != first || len(push.Sent) != 0 {
		t.Fatalf("posted %d in the first round and %d in all, pushed %d; want it told in the first round alone, and no push", first, len(posted), len(push.Sent))
	}
	decides := false
	for i, n := range posted {
		if to[i] != "hub" || !strings.Contains(n.Text, "Cut v0.4 tonight?") {
			t.Errorf("a note to %s about another question, or the hub's own: %q", to[i], n.Text)
		}
		decides = decides || strings.Contains(n.Text, "--decides")
	}
	if !decides {
		t.Errorf("no note to the lead carries the line that decides the question: %+v", posted)
	}
	open, err := d.Notices.OpenNotices(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	kept, cut := map[string]bool{}, map[string]bool{}
	for _, n := range open {
		if n.Channel == notice.ChannelRecord {
			kept[n.Agent] = true
		}
		if n.State == spec.NoticeCut {
			cut[n.Agent] = true
		}
	}
	if !kept["shop-lead"] || !kept["hub"] || !cut["hub"] {
		t.Errorf("open rows %+v: want both questions kept as a record, and the hub's step to the operator cut", open)
	}

	told := d
	told.Notices, told.Tell = rows(), []string{formation.NoticeAsk}
	if _, err := Round(context.Background(), "acme", found[1:], told); err != nil || len(push.Sent) != 1 {
		t.Errorf("a state whose tell lists asks: %v, pushed %d; want the hub's question pushed", err, len(push.Sent))
	}
}

// A kept question is read back from its open rows once, its words without the
// line that told its lead how to decide it, the newest first; a row of another
// finding is none.
//
// What it costs when this fails: a person is shown a command in place of the
// question, or the same question for each one told of it.
func TestAKeptQuestionIsReadBackFromItsRows(t *testing.T) {
	t.Parallel()
	row := func(agent, kind, to, text string, at time.Time) spec.Notice {
		key := Finding{Agent: agent, Kind: kind, Since: at}.Key()
		return spec.Notice{Ask: key, Agent: agent, To: to, Text: agent + " " + kind + ": " + text}
	}
	old := row("hub", Question, "operator", "Pause the fleet?", t0)
	told := row("shop-lead", Question, "hub", "Cut v0.4 tonight?", t0.Add(time.Hour))
	told.Text += " " + notice.DecideLine("shop-lead", told.Ask)
	again := row("shop-lead", Question, "operator", "Cut v0.4 tonight?", t0.Add(time.Hour))
	got := AskedOf([]spec.Notice{old, told, again, row("hub", IdleLead, "operator", "idle", t0)})
	want := []Asked{{Agent: "shop-lead", Key: told.Ask, Text: "Cut v0.4 tonight?", At: t0.Add(time.Hour)}, {Agent: "hub", Key: old.Ask, Text: "Pause the fleet?", At: t0}}
	if len(got) != 2 || got[0].Key != want[0].Key || got[0].Text != want[0].Text || !got[0].At.Equal(want[0].At) || got[1].Text != want[1].Text || got[1].Agent != "hub" {
		t.Errorf("the questions read back as %+v, want %+v", got, want)
	}
}
