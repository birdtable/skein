package notice

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/notice/fake"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// noon is a set clock's start, outside any quiet span the tests set.
func noon() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }

// A sent is one send the round made.
type sent struct {
	to, channel, text string
}

// fleet is a store and the sends made into it, round after round.
type fleet struct {
	store *fake.Notices
	sends []sent
	fail  bool
	keep  func(spec.Notice) bool
	// unattended and tell are the phase's: nobody watches, and the kinds a
	// person is still sent.
	unattended bool
	tell       []string
}

func newFleet() *fleet { return &fleet{store: fake.New()} }

// round runs one round at now with notify and asks.
func (f *fleet) round(t *testing.T, n *formation.Notify, now time.Time, asks ...Ask) Result {
	t.Helper()
	r := Round{Project: "acme", Notify: n, Now: now, Asks: asks, Store: f.store, Keep: f.keep, Unattended: f.unattended, Tell: f.tell, Send: func(_ context.Context, b []spec.Notice, text string) error {
		if f.fail {
			return errors.New("the channel is down")
		}
		f.sends = append(f.sends, sent{b[0].To, b[0].Channel, text})
		return nil
	}}
	res, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// toOperator routes kinds to the operator's push channel.
func toOperator(escalate string, kinds ...string) formation.NotifyRoute {
	return formation.NotifyRoute{Kinds: kinds, To: formation.ToOperator, Channels: []string{formation.ChannelPush}, Escalate: escalate}
}

// toLead routes kinds to the agent's lead's inbox.
func toLead(kinds ...string) formation.NotifyRoute {
	return formation.NotifyRoute{Kinds: kinds, To: formation.ToLead, Channels: []string{formation.ChannelInbox}}
}

// waiting is an ask: builder-2 waits on a person.
func waiting() Ask {
	return Ask{Key: "builder-2|waiting|12:00", Agent: "builder-2", Lead: "shop-lead", Kind: formation.NoticeAsk, Text: "builder-2 is waiting on a person"}
}

// The same ask raised in two rounds is one row and one send.
//
// What it costs when this fails: a person is pushed every round about the
// one thing.
func TestAnAskInTwoRoundsIsOneRowAndOneSend(t *testing.T) {
	t.Parallel()
	f := newFleet()
	n := &formation.Notify{Routes: []formation.NotifyRoute{toOperator("", formation.NoticeAsk)}}
	f.round(t, n, noon(), waiting())
	f.round(t, n, noon().Add(time.Minute), waiting())
	if rows := f.store.All(); len(rows) != 1 || rows[0].State != spec.NoticeSent || rows[0].To != formation.ToOperator {
		t.Errorf("rows: %+v", rows)
	}
	if len(f.sends) != 1 || f.sends[0].text != waiting().Text {
		t.Errorf("sends: %+v", f.sends)
	}
}

// With no route nothing is added or sent; a route adds one row for each
// channel it names, and tells the agent's lead where it says lead.
//
// What it costs when this fails: a fleet that set no route is pushed
// anyway, or a route reaches one channel of two.
func TestNoRouteSendsNothingAndARouteIsOneRowPerChannel(t *testing.T) {
	t.Parallel()
	none := newFleet()
	none.round(t, nil, noon(), waiting())
	none.round(t, &formation.Notify{Routes: []formation.NotifyRoute{toLead(formation.NoticeInfo)}}, noon(), waiting())
	if len(none.store.All()) != 0 || len(none.sends) != 0 {
		t.Errorf("no route for the kind: %+v, %+v", none.store.All(), none.sends)
	}
	two := newFleet()
	// The decision takes any channel the roster's check let through; the
	// second stands for one a later adapter adds.
	route := toOperator("", formation.NoticeAsk)
	route.Channels = []string{formation.ChannelPush, "desktop"}
	res := two.round(t, &formation.Notify{Routes: []formation.NotifyRoute{route, toLead(formation.NoticeAsk)}}, noon(), waiting())
	if res.Added != 2 || len(two.sends) != 2 || two.sends[0].channel == two.sends[1].channel {
		t.Errorf("one route, two channels: %+v, %+v", res, two.sends)
	}
	lead := newFleet()
	lead.round(t, &formation.Notify{Routes: []formation.NotifyRoute{toLead(formation.NoticeAsk)}}, noon(), waiting())
	if len(lead.sends) != 1 || lead.sends[0].to != "shop-lead" || lead.sends[0].channel != formation.ChannelInbox {
		t.Errorf("to lead: %+v", lead.sends)
	}
}

// An info notice is held for the digest span and the ones of that span go
// out once, as one; an ask is never held for it.
//
// What it costs when this fails: a quiet fleet's small news arrives as a
// stream of pushes, or an ask waits on a digest.
func TestInfoIsHeldForTheDigestAndSentOnceAsOne(t *testing.T) {
	t.Parallel()
	f := newFleet()
	n := &formation.Notify{Digest: "30m", Routes: []formation.NotifyRoute{toOperator("", formation.NoticeInfo, formation.NoticeAsk)}}
	one := Ask{Key: "a|idle", Agent: "builder-2", Kind: formation.NoticeInfo, Text: "builder-2 is idle"}
	two := Ask{Key: "b|idle", Agent: "web-builder", Kind: formation.NoticeInfo, Text: "web-builder is idle"}
	f.round(t, n, noon().Add(5*time.Minute), one, waiting())
	if len(f.sends) != 1 || f.sends[0].text != waiting().Text {
		t.Fatalf("the ask goes at once, the info waits: %+v", f.sends)
	}
	f.round(t, n, noon().Add(10*time.Minute), one, two, waiting())
	f.round(t, n, noon().Add(29*time.Minute), one, two, waiting())
	if len(f.sends) != 1 {
		t.Fatalf("inside the digest span: %+v", f.sends)
	}
	f.round(t, n, noon().Add(30*time.Minute), one, two, waiting())
	f.round(t, n, noon().Add(31*time.Minute), one, two, waiting())
	if len(f.sends) != 2 || f.sends[1].text != "builder-2 is idle\nweb-builder is idle" {
		t.Errorf("the digest: %+v", f.sends)
	}
}

// Inside the quiet span a kind that is not urgent waits for its end, and
// an urgent kind goes at once.
//
// What it costs when this fails: the operator is woken at three for news,
// or not woken for an ask that waits on them.
func TestQuietHoldsAllButTheUrgentKinds(t *testing.T) {
	t.Parallel()
	night := time.Date(2026, 12, 7, 23, 0, 0, 0, time.UTC)
	f := newFleet()
	n := &formation.Notify{Quiet: "22:00-07:00", Urgent: []string{formation.NoticeAsk}, Routes: []formation.NotifyRoute{toOperator("", formation.NoticeInfo, formation.NoticeAsk)}}
	idle := Ask{Key: "a|idle", Agent: "builder-2", Kind: formation.NoticeInfo, Text: "builder-2 is idle"}
	f.round(t, n, night, idle, waiting())
	if len(f.sends) != 1 || f.sends[0].text != waiting().Text {
		t.Fatalf("at 23:00: %+v", f.sends)
	}
	f.round(t, n, night.Add(7*time.Hour+59*time.Minute), idle, waiting())
	if len(f.sends) != 1 {
		t.Fatalf("at 06:59: %+v", f.sends)
	}
	f.round(t, n, night.Add(8*time.Hour), idle, waiting())
	if len(f.sends) != 2 || f.sends[1].text != idle.Text {
		t.Errorf("at 07:00: %+v", f.sends)
	}
	if end, in := quietEnd("12:00-13:00", noon().Add(-time.Minute)); in || !end.IsZero() {
		t.Errorf("11:59 is outside 12:00-13:00: %v %v", end, in)
	}
}

// An ask still open past a route's escalate adds one row for the next
// step, sent once; when the ask is answered every open row of it is closed
// and no later step is sent.
//
// What it costs when this fails: an ask nobody answers is never taken up
// the ladder, or one that was answered keeps climbing it.
func TestEscalationAddsTheNextStepAndAnAnswerClosesEveryRow(t *testing.T) {
	t.Parallel()
	f := newFleet()
	n := &formation.Notify{Routes: []formation.NotifyRoute{
		{Kinds: []string{formation.NoticeAsk}, To: formation.ToLead, Channels: []string{formation.ChannelInbox}, Escalate: "20m"},
		toOperator("20m", formation.NoticeAsk),
		toOperator("", formation.NoticeAsk), // a third step, never reached
	}}
	f.round(t, n, noon(), waiting())
	f.round(t, n, noon().Add(19*time.Minute), waiting())
	if len(f.sends) != 1 || f.sends[0].to != "shop-lead" {
		t.Fatalf("before escalate: %+v", f.sends)
	}
	f.round(t, n, noon().Add(20*time.Minute), waiting())
	f.round(t, n, noon().Add(21*time.Minute), waiting())
	if len(f.sends) != 2 || f.sends[1].to != formation.ToOperator {
		t.Fatalf("after escalate: %+v", f.sends)
	}
	res := f.round(t, n, noon().Add(22*time.Minute)) // answered: the ask is no longer open
	f.round(t, n, noon().Add(time.Hour))
	if res.Closed != 2 || len(f.sends) != 2 {
		t.Errorf("answered: closed %d, sends %+v", res.Closed, f.sends)
	}
	for _, r := range f.store.All() {
		if r.State != spec.NoticeClosed || r.Step > 2 {
			t.Errorf("a row after the answer: %+v", r)
		}
	}
}

// A send that fails is kept, failed, and tried again after a wait that
// doubles; it is never marked sent.
//
// What it costs when this fails: a push lost to a channel that was down
// for a minute is never sent, or is sent every round while it is down.
func TestAFailedSendIsTriedAgainAfterAWait(t *testing.T) {
	t.Parallel()
	f := newFleet()
	n := &formation.Notify{Routes: []formation.NotifyRoute{toOperator("", formation.NoticeAsk)}}
	f.fail = true
	if res := f.round(t, n, noon(), waiting()); len(res.Errs) != 1 || f.store.All()[0].State != spec.NoticeFailed {
		t.Fatalf("a failed send: %+v %+v", res, f.store.All())
	}
	f.fail = false
	f.round(t, n, noon().Add(30*time.Second), waiting())
	if len(f.sends) != 0 {
		t.Fatalf("inside the wait: %+v", f.sends)
	}
	f.round(t, n, noon().Add(time.Minute), waiting())
	if len(f.sends) != 1 || f.store.All()[0].State != spec.NoticeSent || f.store.All()[0].Attempts != 2 {
		t.Errorf("after the wait: %+v %+v", f.sends, f.store.All())
	}
}

// A channel carries a notice as its content class allows, and a class
// skein does not know is refused, by Check and by the send.
//
// What it costs when this fails: a channel that leaves the machine carries
// what the roster said it must not.
func TestAChannelCarriesWhatItsContentAllows(t *testing.T) {
	t.Parallel()
	ask := Ask{Key: "a", Agent: "builder-2", Kind: formation.NoticeAsk, Text: "builder-2 asks about the secret ghp_" + strings.Repeat("a", 36)}
	for class, want := range map[string]func(string) bool{
		"":     func(s string) bool { return s == ask.Text },
		"full": func(s string) bool { return s == ask.Text },
		"redacted": func(s string) bool {
			return strings.HasPrefix(s, "builder-2 asks about the secret") && !strings.Contains(s, "ghp_")
		},
		"hash": func(s string) bool {
			return strings.HasPrefix(s, "builder-2 ask ") && len(s) == len("builder-2 ask ")+12
		},
		"pointer": func(s string) bool { return s == "a notice about builder-2: skein status says more" },
	} {
		f := newFleet()
		n := &formation.Notify{Routes: []formation.NotifyRoute{toOperator("", formation.NoticeAsk)}, Channels: map[string]formation.NotifyChannel{formation.ChannelPush: {Content: class}}}
		f.round(t, n, noon(), ask)
		if len(f.sends) != 1 || !want(f.sends[0].text) {
			t.Errorf("content %q: %+v", class, f.sends)
		}
	}
	bad := &formation.Notify{Routes: []formation.NotifyRoute{toOperator("", formation.NoticeAsk)}, Channels: map[string]formation.NotifyChannel{formation.ChannelPush: {Content: "redact"}}}
	if errs := Check(bad); len(errs) != 1 || !strings.Contains(errs[0].Error(), "Did you mean redacted?") {
		t.Errorf("Check: %v", errs)
	}
	f := newFleet()
	if res := f.round(t, bad, noon(), ask); len(f.sends) != 0 || len(res.Errs) != 1 {
		t.Errorf("a send on a channel of no class: %+v %+v", res, f.sends)
	}
	if errs := Check(nil); errs != nil {
		t.Errorf("no [notify]: %v", errs)
	}
}

// Rows that can't be read stop the round before any send.
//
// What it costs when this fails: a database that can't be read makes every
// round a first one, and every ask is pushed again.
func TestUnreadRowsSendNothing(t *testing.T) {
	t.Parallel()
	sends := 0
	r := Round{Project: "acme", Notify: &formation.Notify{Routes: []formation.NotifyRoute{toOperator("", formation.NoticeAsk)}}, Now: noon(), Asks: []Ask{waiting()},
		Store: unreadable{}, Send: func(context.Context, []spec.Notice, string) error { sends++; return nil }}
	if _, err := r.Run(context.Background()); err == nil || sends != 0 {
		t.Errorf("err %v, sends %d", err, sends)
	}
	if !slices.Equal(formation.DefaultUrgent(), []string{formation.NoticeAsk, formation.NoticeApproval}) {
		t.Errorf("default urgent: %v", formation.DefaultUrgent())
	}
}

// unreadable is a store whose rows can't be read.
type unreadable struct{ spec.Notices }

func (unreadable) OpenNotices(context.Context, string) ([]spec.Notice, error) {
	return nil, errors.New("the database is locked")
}

// An ask's agents are posted to as messages whatever the routes say, with
// no [notify] at all: once each across rounds, at once and never in a
// digest, and its record kept once. A row Keep holds stays open after its
// ask is gone, so the ask coming back within its episode is not told again.
//
// What it costs when this fails: a lead is told the same wait every round,
// or, with no [notify], never told at all; a CI run told to who pushed it
// is told again each time its finding comes back.
func TestAnAsksAgentsAreToldOnceWhateverTheRoutes(t *testing.T) {
	t.Parallel()
	f := newFleet()
	held := func() Ask {
		a := waiting()
		a.Agents, a.Record = []string{"shop-lead", "builder-3"}, true
		return a
	}
	f.keep = func(n spec.Notice) bool { return n.Ask == waiting().Key }
	for _, now := range []time.Time{noon(), noon().Add(time.Minute)} {
		f.round(t, nil, now, held())
	}
	res := f.round(t, nil, noon().Add(2*time.Minute))
	f.keep = nil
	again := f.round(t, nil, noon().Add(3*time.Minute), held())
	want := []sent{{"shop-lead", formation.ChannelInbox, waiting().Text}, {"builder-3", formation.ChannelInbox, waiting().Text}, {ChannelRecord, ChannelRecord, waiting().Text}}
	if !slices.Equal(f.sends, want) {
		t.Errorf("sent %+v, want %+v", f.sends, want)
	}
	if len(res.Rows) != 3 || res.Closed != 0 || again.Closed != 0 || res.Rows[0].State != spec.NoticeSent {
		t.Errorf("kept rows %+v (closed %d, then %d): want the three, sent and open", res.Rows, res.Closed, again.Closed)
	}
}

// An ask that closed and came back is told again, as a new episode; one
// that was info and became an ask climbs the ask's routes from the first,
// with a row it was told as info not told twice.
//
// What it costs when this fails: a fault that clears and returns is never
// told again, or a wait that crosses its threshold never reaches the
// person its kind is routed to, or the lead is told it twice.
func TestAnAskThatComesBackOrGrowsUrgentIsToldAgain(t *testing.T) {
	t.Parallel()
	f := newFleet()
	n := &formation.Notify{Routes: []formation.NotifyRoute{toLead(formation.NoticeInfo, formation.NoticeAsk), toOperator("", formation.NoticeAsk)}}
	n.Routes[0].Escalate = "1m"
	info := waiting()
	info.Kind = formation.NoticeInfo
	f.round(t, n, noon(), info)
	f.round(t, n, noon().Add(time.Minute), waiting())
	f.round(t, n, noon().Add(2*time.Minute), waiting())
	want := []sent{{"shop-lead", formation.ChannelInbox, info.Text}, {formation.ToOperator, formation.ChannelPush, info.Text}}
	if !slices.Equal(f.sends, want) {
		t.Errorf("info then ask: sent %+v, want %+v", f.sends, want)
	}
	f.round(t, n, noon().Add(3*time.Minute))
	f.round(t, n, noon().Add(4*time.Minute), info)
	if len(f.sends) != 3 || f.sends[2] != want[0] {
		t.Errorf("an ask that came back: sent %+v, want the lead told again", f.sends)
	}
}

// spec names the operator's To without importing formation; the two are
// one word.
func TestTheNoticeRowsOperatorIsTheRoutesOperator(t *testing.T) {
	t.Parallel()
	if spec.NoticeToOperator != formation.ToOperator {
		t.Fatalf("spec.NoticeToOperator %q, formation.ToOperator %q", spec.NoticeToOperator, formation.ToOperator)
	}
}

// A notice to the operator that failed stays failing after its ask closes,
// tried no more, until another notice to the operator is delivered.
//
// What it costs when this fails: the channel is down, the ask that found
// it is answered elsewhere, and status and the view say all is well.
func TestAClosedAskKeepsItsFailedNoticeToTheOperatorUntilOneGoesThrough(t *testing.T) {
	t.Parallel()
	f := newFleet()
	n := &formation.Notify{Routes: []formation.NotifyRoute{toOperator("", formation.NoticeAsk)}}
	f.fail = true
	f.round(t, n, noon(), waiting())
	f.round(t, n, noon().Add(time.Minute))
	open, err := f.store.OpenNotices(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	got, failing := spec.FailingOf(open)
	if !failing || got.Count != 1 || !got.Since.Equal(noon()) || !got.Next.IsZero() {
		t.Fatalf("after the ask closed: %+v %v %+v", got, failing, open)
	}
	f.fail = false
	f.round(t, n, noon().Add(2*time.Minute))
	if len(f.sends) != 0 {
		t.Fatalf("a closed ask's notice was sent again: %+v", f.sends)
	}
	other := Ask{Key: "builder-3|waiting|12:03", Agent: "builder-3", Kind: formation.NoticeAsk, Text: "builder-3 is waiting on a person"}
	f.round(t, n, noon().Add(3*time.Minute), other)
	open, err = f.store.OpenNotices(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, failing := spec.FailingOf(open); failing || len(f.sends) != 1 {
		t.Errorf("after one went through: %v %+v %+v", failing, f.sends, open)
	}
	for _, r := range f.store.All() {
		if r.Ask == waiting().Key && r.State != spec.NoticeClosed {
			t.Errorf("the parked row stays open after a delivery: %+v", r)
		}
	}
}
