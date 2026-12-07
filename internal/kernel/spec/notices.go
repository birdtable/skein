package spec

// The Notices slot: the fleet's notice rows, the one memory of what a
// person was told. One row is one notice, keyed by the ask it is about,
// its escalation step, its channel and who it tells, so a second row for
// the same four is refused and an ask is told once to each person on each
// channel at each step.
// Interface only.

import (
	"context"
	"errors"
	"time"
)

// The states a notice row holds: held until its time comes (a digest, the
// quiet span), sent, failed and to be tried again, or closed, its ask
// answered or gone.
const (
	NoticeHeld   = "held"
	NoticeSent   = "sent"
	NoticeFailed = "failed"
	NoticeClosed = "closed"
)

// A Notice is one row of the fleet's notices.
type Notice struct {
	Project string
	// Ask is the key of what the notice is about: one episode of one
	// agent's finding, as the round that raised it names it.
	Ask string
	// Step is the escalation step, from 1: the route the notice went by,
	// among the routes for its kind, in the roster's order.
	Step    int
	Channel string
	// Kind is info, ask or approval.
	Kind string
	// To is who is told: the operator or an agent.
	To string
	// Agent is the agent the ask is about, and Text the line that tells
	// of it.
	Agent string
	Text  string
	State string
	// Due is when a held notice goes, Sent when it went, Closed when its
	// ask closed, Created when the row was added.
	Due, Sent, Closed, Created time.Time
	// Attempts are the sends tried; Err is the last one's failure.
	Attempts int
	Err      string
}

// ErrNoticeExists is a second row for an ask, step, channel and recipient.
var ErrNoticeExists = errors.New("the ask has a notice to this recipient on this channel at this step already")

// Notices keeps the notice rows of a fleet.
type Notices interface { //nolint:iface // a port: adapters/notice/fake fills it and domain/notice calls it, outside spec
	// AddNotice adds n, refusing with ErrNoticeExists a row whose project, ask,
	// step, channel and recipient another row has.
	AddNotice(ctx context.Context, n Notice) error
	// PutNotice writes n over the row with its key: its state, times, attempts
	// and failure.
	PutNotice(ctx context.Context, n Notice) error
	// OpenNotices is every row of project that is not closed.
	OpenNotices(ctx context.Context, project string) ([]Notice, error)
}
