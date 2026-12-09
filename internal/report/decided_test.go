package report

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/notice"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type ledgerLines string

func (l ledgerLines) Ledger(_ context.Context, _, _ string, w io.Writer) error {
	_, err := io.WriteString(w, string(l))
	return err
}

func (l ledgerLines) LedgerAfter(context.Context, string, string, uint64, io.Writer) error {
	return nil
}

// record is n kept as a record, posted to no one.
func record(n spec.Notice) spec.Notice {
	n.Channel = notice.ChannelRecord
	return n
}

type noticeRows struct {
	spec.Notices
	rows []spec.Notice
	err  error
}

func (n noticeRows) OpenNotices(context.Context, string) ([]spec.Notice, error) { return n.rows, n.err }

// An answer sent with --decides is in the report's Decided while it falls in
// the span, and takes its question out of the open ones whenever it was
// given; a cut ask with no answer is open once, at its first row, however
// many steps it took, and so is a question the ask guard recorded,
// kept as a record row whatever its state; a held ask, an info, a sent ask
// and an info kept as a record (a held note's) are not open.
//
// What it costs when this fails: the operator reads the night's decisions
// out of the ledger by hand, or a question an agent answered is shown as
// still waiting on nobody.
func TestTheReportShowsWhatWasDecidedAndWhatIsStillOpen(t *testing.T) {
	t.Parallel()
	since := at(1, 0)
	ledger := ledgerLines(`{"at":"2026-10-21T00:30:00Z","agent":"builder-4","action":"decision","reason":"answered builder-4|ask|2026-10-21T00:10:00Z","by":"shop-lead"}
{"at":"2026-10-21T02:10:00Z","agent":"builder-2","action":"decision","reason":"answered builder-2|ask|2026-10-21T01:30:00Z","by":"shop-lead"}
{"at":"2026-10-21T02:20:00Z","agent":"builder-2","action":"decision","reason":"allow gate"}
{"at":"2026-10-21T02:30:00Z","agent":"builder-2","action":"start","reason":"answered builder-9|ask|x"}
`)
	ask := func(key, agent, state, kind string, step, h, m int) spec.Notice {
		return spec.Notice{Ask: key, Agent: agent, State: state, Kind: kind, Step: step, Text: agent + " asks", Created: at(h, m)}
	}
	rows := noticeRows{rows: []spec.Notice{
		ask("builder-3|ask|b", "builder-3", spec.NoticeCut, "ask", 2, 3, 30),
		ask("builder-3|ask|b", "builder-3", spec.NoticeCut, "ask", 1, 3, 0),
		ask("builder-4|ask|2026-10-21T00:10:00Z", "builder-4", spec.NoticeCut, "ask", 1, 0, 10),
		ask("builder-5|ask|c", "builder-5", spec.NoticeHeld, "ask", 1, 4, 0),
		ask("builder-6|info|d", "builder-6", spec.NoticeCut, "info", 1, 4, 0),
		ask("builder-7|ask|e", "builder-7", spec.NoticeSent, "ask", 1, 4, 0),
		record(ask("hub|asked a person and went on|f", "hub", spec.NoticeSent, "ask", 0, 3, 10)),
		record(ask("builder-8|note held|g", "builder-8", spec.NoticeSent, "info", 0, 3, 10)),
		record(ask("builder-2|ask|2026-10-21T01:30:00Z", "builder-2", spec.NoticeSent, "ask", 0, 1, 30)),
	}}
	q := ReadQuestions(t.Context(), func(string) spec.EngineLedger { return ledger }, func(string) spec.Notices { return rows }, "state", "acme", since)
	want := []Item{{At: at(2, 10), Agent: "builder-2", What: "answered by shop-lead: builder-2|ask|2026-10-21T01:30:00Z"}}
	if !slices.Equal(q.Decided, want) {
		t.Errorf("decided = %+v, want %+v", q.Decided, want)
	}
	open := []Item{{At: at(3, 0), Agent: "builder-3", What: "builder-3 asks (--decides builder-3|ask|b)"},
		{At: at(3, 10), Agent: "hub", What: "hub asks (--decides hub|asked a person and went on|f)"}}
	if !slices.Equal(q.Open, open) {
		t.Errorf("open = %+v, want %+v", q.Open, open)
	}
	if len(q.Unread) != 0 {
		t.Errorf("unread = %v, want none", q.Unread)
	}

	q = ReadQuestions(t.Context(), func(string) spec.EngineLedger { return ledger }, func(string) spec.Notices { return noticeRows{err: errors.New("the socket is closed")} }, "state", "acme", since)
	if len(q.Decided) != 1 || len(q.Unread) != 1 || !strings.Contains(q.Unread[0], "the socket is closed") {
		t.Errorf("a notices read that fails: decided %+v, unread %v; want the decided kept and the failure unread", q.Decided, q.Unread)
	}
	q = ReadQuestions(t.Context(), nil, nil, "state", "acme", since)
	if len(q.Unread) != 1 || q.Decided == nil || q.Open == nil {
		t.Errorf("no Engine wired: %+v, want it unread with empty lists", q)
	}
}
