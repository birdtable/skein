package report

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/notice"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Questions are the questions an unattended phase routed up the chain
// instead of to a person: Decided, each one an agent answered with send
// --decides over the span, from the ledger's lines; Open, each one still
// cut or recorded with no answer, from the notice rows; Unread, what could not be read.
type Questions struct {
	Decided []Item
	Open    []Item
	Unread  []string
	// Notices are the open notice rows read, which the report also counts
	// by recipient (Told); nil where they were not read.
	Notices []spec.Notice
}

// answeredPrefix begins the reason of the ledger's line for an answer.
const answeredPrefix = spec.DecisionAnswered + " "

// ReadQuestions reads project's Questions since since, through the ledger
// and the notices of skein-engine in state. A port that is not wired, or a
// read that fails, is unread, never none.
func ReadQuestions(ctx context.Context, ledger func(string) spec.EngineLedger, notices func(string) spec.Notices, state, project string, since time.Time) Questions {
	q := Questions{Decided: []Item{}, Open: []Item{}}
	if ledger == nil || notices == nil || state == "" {
		q.Unread = append(q.Unread, "the questions decided: the Engine is not wired")
		return q
	}
	answered, err := readAnswers(ctx, ledger(state), project)
	if err != nil {
		q.Unread = append(q.Unread, "the questions decided: "+err.Error())
		return q
	}
	for _, a := range answered {
		if !a.At.Before(since) {
			q.Decided = append(q.Decided, Item{At: a.At, Agent: a.Agent, What: "answered by " + a.By + ": " + a.Ask})
		}
	}
	rows, err := notices(state).OpenNotices(ctx, project)
	if err != nil {
		q.Unread = append(q.Unread, "the questions open: "+err.Error())
		return q
	}
	q.Open, q.Notices = openQuestions(rows, answered), rows
	return q
}

// An answer is one ledger line of an answer to a routed question.
type answer struct {
	At    time.Time
	Agent string
	By    string
	Ask   string
}

// readAnswers is every answer in project's ledger, oldest first.
func readAnswers(ctx context.Context, door spec.EngineLedger, project string) ([]answer, error) {
	var all bytes.Buffer
	if err := door.Ledger(ctx, project, "", &all); err != nil {
		return nil, err
	}
	var out []answer
	for line := range bytes.Lines(all.Bytes()) {
		var l struct {
			At     time.Time `json:"at"`
			Agent  string    `json:"agent"`
			Action string    `json:"action"`
			Reason string    `json:"reason"`
			By     string    `json:"by"`
		}
		if err := json.Unmarshal(line, &l); err != nil {
			return nil, err
		}
		if ask, ok := strings.CutPrefix(l.Reason, answeredPrefix); ok && l.Action == spec.LedgerDecision {
			out = append(out, answer{At: l.At, Agent: l.Agent, By: l.By, Ask: ask})
		}
	}
	slices.SortStableFunc(out, func(a, b answer) int { return a.At.Compare(b.At) })
	return out, nil
}

// openQuestions are the asks among rows that are cut, or kept as a record
// (a question the ask guard recorded), and that no answer decided, one item an ask at its first row's time, oldest first.
func openQuestions(rows []spec.Notice, answered []answer) []Item {
	done := map[string]bool{}
	for _, a := range answered {
		done[a.Ask] = true
	}
	first := map[string]spec.Notice{}
	for _, n := range rows {
		if (n.State != spec.NoticeCut && n.Channel != notice.ChannelRecord) || n.Kind != roster.NoticeAsk || done[n.Ask] {
			continue
		}
		if was, ok := first[n.Ask]; !ok || n.Created.Before(was.Created) {
			first[n.Ask] = n
		}
	}
	out := []Item{}
	for ask, n := range first {
		out = append(out, Item{At: n.Created, Agent: n.Agent, What: n.Text + " (--decides " + ask + ")"})
	}
	slices.SortFunc(out, func(a, b Item) int { return cmp.Or(a.At.Compare(b.At), strings.Compare(a.What, b.What)) })
	return out
}
