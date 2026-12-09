package contract

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Notices checks spec.Notices: a row is added once on its project, ask,
// step, channel and recipient and a second is refused with
// ErrNoticeExists, though one to another recipient is not; Put writes
// over a row and refuses one that is not there; Open is a project's rows
// that are not closed, a cut one among them, by ask, step, channel and
// recipient, with every field as it was put, an unset time unset.
func Notices(t *testing.T, factory func(*testing.T) spec.Notices) {
	t.Helper()
	const shopLead = "shop-lead"
	s, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	row := func(ask string, step int, channel string) spec.Notice {
		return spec.Notice{Project: "acme", Ask: ask, Step: step, Channel: channel, Kind: "ask", To: "operator",
			Agent: "web-builder", Text: "web-builder is waiting on a person", State: spec.NoticeHeld, Due: at, Created: at}
	}
	open := func(project string, want ...spec.Notice) {
		t.Helper()
		got, err := s.OpenNotices(ctx, project)
		if err != nil || !slices.EqualFunc(got, want, sameNotice) {
			t.Errorf("%s's open notices are %+v (%v), want %+v", project, got, err, want)
		}
	}
	open("acme")
	b2, a1push, a1inbox := row("b", 1, "push"), row("a", 1, "push"), row("a", 1, "inbox")
	a2 := row("a", 2, "push")
	a2.Kind, a2.To = "approval", shopLead
	other := row("a", 1, "push")
	other.Project = "tidy"
	lead := row("a", 1, "push")
	lead.To = shopLead
	msg := row("a", 0, "inbox") // a message to an agent, at step 0
	msg.To = shopLead
	for _, n := range []spec.Notice{b2, a2, a1push, lead, a1inbox, other, msg} {
		if err := s.AddNotice(ctx, n); err != nil {
			t.Fatalf("add %+v: %v", n, err)
		}
	}
	again := a1push
	again.Text = "a second line"
	if err := s.AddNotice(ctx, again); !errors.Is(err, spec.ErrNoticeExists) {
		t.Errorf("a second row on one key: %v, want ErrNoticeExists", err)
	}
	open("acme", msg, a1inbox, a1push, lead, a2, b2)
	open("tidy", other)

	a1push.State, a1push.Sent, a1push.Attempts, a1push.Tried = spec.NoticeSent, at.Add(90*time.Second+250*time.Millisecond), 1, at.Add(90*time.Second+250*time.Millisecond)
	a1inbox.State, a1inbox.Due, a1inbox.Attempts, a1inbox.Err = spec.NoticeFailed, at.Add(2*time.Minute), 1, "the channel is down"
	a1inbox.Tried, a1inbox.Failing = at.Add(time.Minute), at.Add(time.Minute)
	b2.State, b2.Closed = spec.NoticeClosed, at.Add(time.Hour)
	a2.State = spec.NoticeCut // to a person while nobody watches: kept, and open
	for _, n := range []spec.Notice{a1push, a1inbox, b2, a2} {
		if err := s.PutNotice(ctx, n); err != nil {
			t.Fatalf("put %+v: %v", n, err)
		}
	}
	open("acme", msg, a1inbox, a1push, lead, a2)
	if err := s.PutNotice(ctx, row("c", 1, "push")); err == nil {
		t.Error("Put of a row that was never added was taken")
	}
	open("acme", msg, a1inbox, a1push, lead, a2)
	b2.State, b2.Closed, b2.Due = spec.NoticeHeld, time.Time{}, at.Add(2*time.Hour) // its ask came back
	if err := s.PutNotice(ctx, b2); err != nil {
		t.Fatalf("put %+v: %v", b2, err)
	}
	open("acme", msg, a1inbox, a1push, lead, a2, b2)
}

func sameNotice(a, b spec.Notice) bool {
	times := a.Due.Equal(b.Due) && a.Sent.Equal(b.Sent) && a.Closed.Equal(b.Closed) && a.Created.Equal(b.Created)
	a.Due, a.Sent, a.Closed, a.Created = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	b.Due, b.Sent, b.Closed, b.Created = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	return times && a == b
}
