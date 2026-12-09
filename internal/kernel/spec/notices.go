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
// quiet span), sent, failed and to be tried again, cut or closed, its ask
// answered or gone. A cut row is one to a person in an unattended phase
// whose [states.<name>] tell does not list its kind: kept, counted as its
// step, and not sent while nobody watches. It is held again once the phase
// is attended, if its ask is still open, and closes with its ask.
const (
	NoticeHeld   = "held"
	NoticeSent   = "sent"
	NoticeFailed = "failed"
	NoticeCut    = "cut"
	NoticeClosed = "closed"
)

// A Notice is one row of the fleet's notices.
type Notice struct {
	Project string `json:"project"`
	// Ask is the key of what the notice is about: one episode of one
	// agent's finding, as the round that raised it names it.
	Ask string `json:"ask"`
	// Step is the escalation step, from 1: the route the notice went by,
	// among the routes for its kind, in the roster's order.
	Step    int    `json:"step"`
	Channel string `json:"channel"`
	// Kind is info, ask or approval.
	Kind string `json:"kind"`
	// To is who is told: the operator or an agent.
	To string `json:"to"`
	// Agent is the agent the ask is about, and Text the line that tells
	// of it.
	Agent string `json:"agent"`
	Text  string `json:"text"`
	State string `json:"state"`
	// Due is when a held notice goes, Sent when it went, Closed when its
	// ask closed, Created when the row was added.
	Due     time.Time `json:"due"`
	Sent    time.Time `json:"sent,omitzero"`
	Closed  time.Time `json:"closed,omitzero"`
	Created time.Time `json:"created"`
	// Attempts are the sends tried; Err is the last one's failure.
	Attempts int    `json:"attempts"`
	Err      string `json:"err,omitempty"`
	// Tried is when the last send was tried, and Failing when the sends
	// began to fail: the first failure since the row was last sent, zero
	// while the last try went.
	Tried   time.Time `json:"tried,omitzero"`
	Failing time.Time `json:"failing,omitzero"`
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

// The paths of a fleet's notices on skein-engine's socket: a row added, a
// row written over, and the read of a fleet's open rows.
const (
	EngineNoticeAddPath = "/notice/add"
	EngineNoticePutPath = "/notice/put"
	EngineNoticesPath   = "/notices"
)

// EngineNotice is one notice row, added or written over in the fleet its
// Project names.
type EngineNotice struct {
	Contract int    `json:"contract"`
	Notice   Notice `json:"notice"`
}

// EngineNoticesAsk asks for the fleet Project's open notices.
type EngineNoticesAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineNotices answers an EngineNoticesAsk: the fleet's rows that are not
// closed, by ask, step, channel and recipient.
type EngineNotices struct {
	Contract int      `json:"contract"`
	Notices  []Notice `json:"notices"`
}
