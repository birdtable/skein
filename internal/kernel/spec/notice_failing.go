package spec

// Whether the notices to the operator are getting through: the one place
// that decides it, for status, doctor and the view. A notice to an
// agent is not part of it.

import (
	"fmt"
	"time"
)

// NoticeToOperator is a notice row's To for the operator, the one person
// a route names: formation.ToOperator, which domain/notice's test
// holds it to.
const NoticeToOperator = "operator"

// A NoticesFailing is the notices to the operator not delivered: how many, since
// the first of them failed, when the last try was and what it said, and
// when skein tries again, zero where it tries none of them.
type NoticesFailing struct {
	Count              int
	Since, Tried, Next time.Time
	Err                string
}

// FailingOf is the open notices to the operator that failed and were tried
// after the last one delivered, and false where none is: a notice to the
// operator delivered again clears it. An ask that closes does not: its
// failed row stays open, its Closed set and tried no more, until one is
// delivered (domain/notice), and Next is the next try of a row still tried,
// zero where none is.
func FailingOf(open []Notice) (NoticesFailing, bool) {
	var delivered time.Time
	for _, n := range open {
		if n.To == NoticeToOperator && n.State == NoticeSent && n.Sent.After(delivered) {
			delivered = n.Sent
		}
	}
	var f NoticesFailing
	for _, n := range open {
		if n.To != NoticeToOperator || n.State != NoticeFailed || !n.Tried.After(delivered) {
			continue
		}
		f.Count++
		since := n.Failing
		if since.IsZero() {
			since = n.Tried
		}
		if f.Since.IsZero() || since.Before(f.Since) {
			f.Since = since
		}
		if n.Tried.After(f.Tried) {
			f.Tried, f.Err = n.Tried, n.Err
		}
		if n.Closed.IsZero() && (f.Next.IsZero() || n.Due.Before(f.Next)) {
			f.Next = n.Due
		}
	}
	return f, f.Count > 0
}

// Line is what status and doctor say of f, its times of day in loc:
// "3 notices to you not delivered since 22:41: the last try, at 23:05,
// failed: <why>".
func (f NoticesFailing) Line(loc *time.Location) string {
	noun := "notices"
	if f.Count == 1 {
		noun = "notice"
	}
	return fmt.Sprintf("%d %s to you not delivered since %s: the last try, at %s, failed: %s",
		f.Count, noun, f.Since.In(loc).Format("15:04"), f.Tried.In(loc).Format("15:04"), f.Err)
}

// NextAt is the time of day skein tries again, in loc.
func (f NoticesFailing) NextAt(loc *time.Location) string { return f.Next.In(loc).Format("15:04") }

// NoticesHeadline is the view's Needs-you item's headline while the
// notices to the operator fail, and a condition strip's text: it changes
// when failing starts or ends, never per try.
const NoticesHeadline = "Notices to you are not getting through"

// NoticesTitle is who the item is about, as a list's Who column reads it:
// the operator's own notices, which name no agent.
const NoticesTitle = "Your notices"

// What is the view's item under NoticesHeadline, its times in loc: the
// count, the first failure and the last try. The view hands it the
// server's zone, so a page read from another zone reads the machine's
// times: a known limit while the view is one person's machine.
func (f NoticesFailing) What(loc *time.Location) string {
	return fmt.Sprintf("%d since %s. The last try, at %s: %s.",
		f.Count, f.Since.In(loc).Format("15:04"), f.Tried.In(loc).Format("15:04"), f.Err)
}

// NoticesUnread is the line where the notice rows could not be read: never
// silence, never sent and never 0.
func NoticesUnread(why string) string { return "whether notices reach you is unread: " + why }

// NoticeNoChannel is a notice's failure while machine.toml names no push
// channel: the worker's round's words, which doctor counts by.
const NoticeNoChannel = "no push channel: machine.toml's [notify] names none"

// NoChannelSince is how many of the notices to the operator in open
// failed for want of a push channel, their last try at or after since.
func NoChannelSince(open []Notice, since time.Time) int {
	count := 0
	for _, n := range open {
		if n.To == NoticeToOperator && n.State == NoticeFailed && n.Err == NoticeNoChannel && !n.Tried.Before(since) {
			count++
		}
	}
	return count
}
