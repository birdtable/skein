package watch

import (
	"context"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A turn the API failed is continued: one note from skein to the agent
// itself once RetryGap has passed, not before, not while the turn it began
// runs, and not twice for one failed turn however many rounds read it,
// never pushed to a person whatever the routes say. Past Retries failed
// turns in a row its lead is told once for the run instead, and a good
// turn end starts the count again.
//
// What it costs when this fails: an overloaded API at 03:00 leaves a fleet
// idle at its prompts until morning, or a hard failure is continued
// forever with no one told.
func TestAFailedTurnIsContinuedThenTold(t *testing.T) {
	t.Parallel()
	idle := builder
	idle.State = contract.Idle
	failed := func(minute int) spec.SpoolEvent {
		return ev(minute, spec.SpoolTurnError, map[string]any{"error": "server_error", "why": "server_error"})
	}
	events := []spec.SpoolEvent{ev(0, spec.SpoolTurnStart, nil), failed(1)}
	if f := Assess(idle, events, t0.Add(2*time.Minute+59*time.Second), Defaults); len(f) != 0 {
		t.Errorf("continued inside the gap: %+v", f)
	}
	f := Assess(idle, events, t0.Add(3*time.Minute), Defaults)
	if len(f) != 1 || f[0].Kind != TurnContinue || f[0].Lead != "" || len(f[0].Senders) != 1 || f[0].Senders[0] != "builder-2" ||
		!strings.Contains(f[0].Detail, "server_error at 02:01Z") || !strings.Contains(f[0].Detail, "continue 1 of 3") {
		t.Fatalf("one failed turn: %+v", f)
	}

	var posted []spec.InboxNote
	push := &nfake.Fake{}
	everything := &formation.Notify{Routes: []formation.NotifyRoute{{Kinds: []string{formation.NoticeInfo, formation.NoticeAsk}, To: formation.ToOperator, Channels: []string{formation.ChannelPush}}}}
	d := Deps{Notices: rows(), Notify: everything, Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return t0.Add(3 * time.Minute) }, Notifier: push,
		Post: func(_ context.Context, _ paths.Dirs, _, to string, n spec.InboxNote) error {
			if to != "builder-2" {
				t.Errorf("a continue went to %s", to)
			}
			posted = append(posted, n)
			return nil
		}}
	for range 3 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 1 || posted[0].From != "skein" || !strings.HasPrefix(posted[0].Text, "continue: ") || strings.Contains(posted[0].Text, "acts on nothing") || len(push.Sent) != 0 {
		t.Errorf("a continue is posted to its agent once and pushed to no one: %+v, %d pushed", posted, len(push.Sent))
	}

	running := append(events, ev(4, spec.SpoolTurnStart, map[string]any{"from": "skein"}))
	if f := Assess(idle, running, t0.Add(10*time.Minute), Defaults); len(f) != 0 {
		t.Errorf("a continued turn that has not ended: %+v", f)
	}
	run := append(running, failed(5), ev(6, spec.SpoolTurnStart, nil), failed(7), ev(8, spec.SpoolTurnStart, nil), failed(9))
	if f := Assess(idle, run, t0.Add(12*time.Minute), Defaults); len(f) != 1 || f[0].Kind != TurnFailed || f[0].Lead != "shop-lead" || !f[0].Since.Equal(t0.Add(time.Minute)) ||
		!strings.Contains(f[0].Detail, "4 turns in a row ended on server_error") {
		t.Errorf("past three continues the lead is told, dated from the run's first: %+v", f)
	}
	healed := append(run, ev(10, spec.SpoolTurnStart, nil), ev(11, spec.SpoolTurnEnd, nil), ev(12, spec.SpoolTurnStart, nil), failed(13))
	if f := Assess(idle, healed, t0.Add(16*time.Minute), Defaults); len(f) != 1 || f[0].Kind != TurnContinue || !strings.Contains(f[0].Detail, "continue 1 of 3") {
		t.Errorf("a good turn end starts the count again: %+v", f)
	}
	none := Defaults
	none.Retries = 0
	if f := Assess(idle, events, t0.Add(time.Hour), none); len(f) != 1 || f[0].Kind != TurnFailed {
		t.Errorf("turn_retries 0 continues nothing and tells the lead: %+v", f)
	}
}

// An agent the account's limit stopped is left alone until the reset its
// note gives: a note waiting for it is no stall, and its failed turn is no
// failed-turn continue, since another turn would end on the limit again.
//
// What it costs when this fails: every weekly limit is a stall notice for
// each agent on the account, and skein spends their turns waking them into
// the same wall.
func TestALimitedAgentIsLeftAlone(t *testing.T) {
	t.Parallel()
	events := []spec.SpoolEvent{
		ev(0, spec.SpoolTurnStart, map[string]any{"from": "shop-lead"}),
		ev(1, spec.SpoolTurnError, map[string]any{"error": contract.TurnLimit, "why": contract.TurnLimit}),
	}
	limited := builder
	limited.State, limited.Note, limited.Inbox = contract.Idle, "limit, until 05:00Z", new(1)
	limited.LimitUntil = t0.Add(3 * time.Hour)
	for _, f := range Assess(limited, events, t0.Add(2*time.Hour), Defaults) {
		if f.Kind != TurnLimited {
			t.Errorf("a limited agent was told of: %+v", f)
		}
	}
	limited.Note, limited.LimitUntil = contract.LimitNote, time.Time{}
	if f := Assess(limited, events, t0.Add(2*time.Hour), Defaults); len(f) != 0 {
		t.Errorf("a limited agent whose reset is unread was told of: %+v", f)
	}
}

// A turn the account's limit ended is continued once its reset and
// limit_resume_after have passed: none before, one note from skein to the
// agent itself after, never to a person, and not twice however many rounds
// read it. The reset is the one its account's windows said while the window
// was full, kept as a record told to no one, so the round after the window
// has reset, when the switcher no longer says when, still knows it. A reset
// never read gets no continue, and a turn begun since ends it.
//
// What it costs when this fails: a fleet limited at 03:00 sits idle past the
// reset until a person wakes it, or is woken before the reset into the same
// wall, or twice.
func TestALimitedTurnIsContinuedOnceAfterItsReset(t *testing.T) {
	t.Parallel()
	events := []spec.SpoolEvent{
		ev(0, spec.SpoolTurnStart, nil),
		ev(1, spec.SpoolTurnError, map[string]any{"error": contract.TurnLimit, "why": contract.TurnLimit}),
	}
	reset := t0.Add(3 * time.Hour)
	limited := builder
	limited.State, limited.Note, limited.LimitUntil = contract.Idle, "limit, until 05:00Z", reset

	f := Assess(limited, events, t0.Add(2*time.Hour), Defaults)
	if len(f) != 1 || f[0].Kind != TurnLimited || !f[0].Until.Equal(reset) || !f[0].Since.Equal(t0.Add(time.Minute)) {
		t.Fatalf("before the reset, its record and no continue: %+v", f)
	}
	var posted []spec.InboxNote
	var recorded []spec.SpoolEvent
	push := &nfake.Fake{}
	everything := &formation.Notify{Routes: []formation.NotifyRoute{{Kinds: []string{formation.NoticeInfo, formation.NoticeAsk}, To: formation.ToOperator, Channels: []string{formation.ChannelPush}}}}
	now := t0.Add(2 * time.Hour)
	d := Deps{Notices: rows(), Notify: everything, Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now }, Notifier: push,
		Post: func(_ context.Context, _ paths.Dirs, _, to string, n spec.InboxNote) error {
			if to != "builder-2" {
				t.Errorf("a continue went to %s", to)
			}
			posted = append(posted, n)
			return nil
		},
		Record: func(_ paths.Dirs, e spec.SpoolEvent) error { recorded = append(recorded, e); return nil }}
	if _, err := Round(context.Background(), "acme", f, d); err != nil {
		t.Fatal(err)
	}
	if len(posted) != 0 || len(push.Sent) != 0 || len(recorded) != 1 || recorded[0].Str("finding") != TurnLimited {
		t.Fatalf("the reset is kept as a record told to no one: %d posted, %d pushed, %+v", len(posted), len(push.Sent), recorded)
	}
	// the record as the next round reads it, through JSON as the Engine keeps it
	kept := recorded[0]
	kept.Data = map[string]any{"finding": TurnLimited, "since": t0.Add(time.Minute).Format(time.RFC3339Nano), "until": reset.Format(time.RFC3339Nano)}
	events = append(events, kept)

	reset2 := limited
	reset2.Note, reset2.LimitUntil = contract.LimitNote, time.Time{} // the window has reset: the switcher says no full window
	if f := Assess(reset2, events, reset.Add(Defaults.ResumeAfter-time.Second), Defaults); len(f) != 0 {
		t.Errorf("continued inside limit_resume_after past the reset: %+v", f)
	}
	f = Assess(reset2, events, reset.Add(Defaults.ResumeAfter), Defaults)
	if len(f) != 1 || f[0].Kind != TurnResumed || f[0].Lead != "" || len(f[0].Senders) != 1 || f[0].Senders[0] != "builder-2" ||
		!strings.Contains(f[0].Detail, "usage limit at 02:01Z") || !strings.Contains(f[0].Detail, "reset at Wed 21 Oct 05:00Z") {
		t.Fatalf("past the reset, one continue from the kept record: %+v", f)
	}
	now = reset.Add(Defaults.ResumeAfter)
	for range 3 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 1 || posted[0].From != "skein" || !strings.HasPrefix(posted[0].Text, "continue: ") || len(push.Sent) != 0 {
		t.Errorf("a limit's continue is posted to its agent once and pushed to no one: %+v, %d pushed", posted, len(push.Sent))
	}

	if f := Assess(reset2, events[:2], reset.Add(time.Hour), Defaults); len(f) != 0 {
		t.Errorf("a reset never read was continued: %+v", f)
	}
	begun := append(append([]spec.SpoolEvent{}, events...), ev(400, spec.SpoolTurnStart, map[string]any{"from": "skein"}))
	if f := Assess(reset2, begun, reset.Add(time.Hour), Defaults); len(f) != 0 {
		t.Errorf("a turn begun since the limit: %+v", f)
	}
}
