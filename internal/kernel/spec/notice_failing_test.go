package spec

import (
	"testing"
	"time"
)

// The notices to the operator not delivered are counted from the first
// failure to the last try, and clear once one to the operator goes again;
// a notice to an agent, and a held one, are not part of it.
//
// What it costs when this fails: the channel to the operator is down and
// nothing the operator looks at says so, or a line that says so stays
// after the channel works again.
func TestTheNoticesToTheOperatorFailFromTheFirstFailureUntilOneGoes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 22, 41, 0, 0, time.UTC)
	failed := func(ask string, first, tried, due time.Duration, err string) Notice {
		return Notice{Ask: ask, To: NoticeToOperator, State: NoticeFailed, Failing: at.Add(first), Tried: at.Add(tried), Due: at.Add(due), Err: err}
	}
	a := failed("a", 0, 20*time.Minute, 28*time.Minute, "ntfy answered 500")
	b := failed("b", 5*time.Minute, 24*time.Minute, 28*time.Minute, "ntfy answered 502 Bad Gateway")
	c := failed("c", 10*time.Minute, 10*time.Minute, 12*time.Minute, "ntfy answered 502 Bad Gateway")
	agent := Notice{Ask: "d", To: "hub", State: NoticeFailed, Failing: at.Add(-time.Hour), Tried: at.Add(30 * time.Minute), Err: "the inbox is full"}
	held := Notice{Ask: "e", To: NoticeToOperator, State: NoticeHeld, Due: at}
	f, ok := FailingOf([]Notice{a, b, c, agent, held})
	if !ok || f.Count != 3 || !f.Since.Equal(at) || !f.Tried.Equal(at.Add(24*time.Minute)) || !f.Next.Equal(at.Add(12*time.Minute)) {
		t.Fatalf("%+v %v", f, ok)
	}
	if got, want := f.Line(time.UTC), "3 notices to you not delivered since 22:41: the last try, at 23:05, failed: ntfy answered 502 Bad Gateway"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if f.NextAt(time.UTC) != "22:53" {
		t.Errorf("next at %s", f.NextAt(time.UTC))
	}
	one, _ := FailingOf([]Notice{b})
	if got := one.Line(time.UTC); got != "1 notice to you not delivered since 22:46: the last try, at 23:05, failed: ntfy answered 502 Bad Gateway" {
		t.Errorf("%q", got)
	}
	sent := Notice{Ask: "f", To: NoticeToOperator, State: NoticeSent, Sent: at.Add(25 * time.Minute)}
	if f, ok := FailingOf([]Notice{a, b, sent}); ok {
		t.Errorf("a notice delivered after every try still fails: %+v", f)
	}
	again := failed("g", 26*time.Minute, 26*time.Minute, 27*time.Minute, "no network")
	if f, ok := FailingOf([]Notice{a, sent, again}); !ok || f.Count != 1 || f.Err != "no network" {
		t.Errorf("a failure after the delivery: %+v %v", f, ok)
	}
	if _, ok := FailingOf([]Notice{agent, held}); ok {
		t.Error("a notice to an agent, or one held, fails the operator's")
	}
}

// A notice to the operator that failed for want of a push channel counts
// from since on; one that failed for another reason, one to an agent and
// one tried before since do not.
//
// What it costs when this fails: doctor's count of the day's notices lost
// to a missing channel is wrong, or counts a failure that was the
// channel's own.
func TestNoChannelSinceCountsOnlyTheOperatorsNoChannelFailures(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	row := func(to, err string, tried time.Time) Notice {
		return Notice{To: to, State: NoticeFailed, Err: err, Tried: tried}
	}
	open := []Notice{
		row(NoticeToOperator, NoticeNoChannel, since.Add(time.Hour)),
		row(NoticeToOperator, NoticeNoChannel, since),
		row(NoticeToOperator, NoticeNoChannel, since.Add(-time.Minute)),
		row(NoticeToOperator, "the ntfy channel answered 502 Bad Gateway", since.Add(time.Hour)),
		row("hub", NoticeNoChannel, since.Add(time.Hour)),
		{To: NoticeToOperator, State: NoticeSent, Err: NoticeNoChannel, Tried: since.Add(time.Hour)},
	}
	if got := NoChannelSince(open, since); got != 2 {
		t.Errorf("NoChannelSince = %d, want 2", got)
	}
}
