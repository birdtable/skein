//go:build cgo

package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A decision is one row, found by its id: put twice it is still one row and
// keeps the first answer, and every decision of a machine points at the one
// source made for it.
//
// What it costs when this fails: a hook that asks again rewrites what it was
// told, or a decision points at no source.
func TestADecisionPutTwiceIsOneRow(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	deny := spec.Decision{ID: "q1", Project: "acme", Machine: "box", Run: "r1", Rule: "gate", Hook: "PreToolUse",
		Outcome: spec.DecisionDeny, Asked: at0(t), Decided: at0(t).Add(time.Millisecond)}
	again := deny
	again.Outcome = spec.DecisionAllow
	waiting := spec.Decision{ID: "q2", Project: "acme", Machine: "box", Outcome: spec.DecisionUnread, Asked: at0(t)}
	for _, d := range []spec.Decision{deny, again, waiting} {
		if err := w.PutDecision(ctx, d, nil); err != nil {
			t.Fatal(err)
		}
	}
	const row = `SELECT concat_ws(' ', kind, "by", run_id, rule_key, hook_name, outcome,
		CASE WHEN decided_at IS NULL THEN 'waits' ELSE 'decided' END) FROM decisions WHERE id = ?`
	for id, want := range map[string]string{
		"q1": "guard skein r1 gate PreToolUse deny decided",
		"q2": "guard skein unread waits", // concat_ws leaves a NULL out
	} {
		var got string
		if err := w.s.db.QueryRowContext(ctx, row, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s reads back %q (%v), want %q", id, got, err, want)
		}
	}
	var sources, pointed int
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*), (SELECT count(*) FROM decisions d JOIN sources s ON s.id = d.source_id) FROM sources`).
		Scan(&sources, &pointed); err != nil || sources != 1 || pointed != 2 {
		t.Errorf("%d sources and %d decisions pointing at one (%v), want 1 and 2", sources, pointed, err)
	}
}

// The events that come with a decision go in with it, in one transaction, and
// put again they change nothing. One the store refuses, before the
// transaction or in it, or that moves its agent's state, refuses the decision
// too, and nothing of it is written.
//
// What it costs when this fails: a guarded call waits for a commit more than
// it needs, or history holds a decision and lacks the call it was about.
func TestADecisionAndItsEventsAreOneWriteOrNone(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	d := spec.Decision{ID: "q1", Project: "acme", Machine: "box", Agent: "builder-2", Outcome: spec.DecisionAllow, Asked: at0(t)}
	ev := func(id, kind string) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: at0(t), Project: "acme", Agent: "builder-2", Session: "s-1", Kind: kind, Src: spec.SrcHook}
	}
	payload := []byte("a command too large for its row")
	large := ev("e2", "PreToolUse")
	large.DataBlob, large.DataBytes = digestOf(payload), len(payload)
	count := func() (events, decisions int) {
		t.Helper()
		if err := w.s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM events), (SELECT count(*) FROM decisions)`).Scan(&events, &decisions); err != nil {
			t.Fatal(err)
		}
		return events, decisions
	}
	for name, bad := range map[string]spec.SpoolEvent{"no kind": ev("e3", ""), "a start": ev("e3", spec.SpoolSessionStart)} {
		if err := w.PutDecision(ctx, d, []spec.EventPut{{Event: ev("e1", "PreToolUse")}, {Event: bad}}); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("with an event of %s: %v, want a refused row", name, err)
		}
	}
	odd := d
	odd.Outcome = "maybe" // the record's own check, in the transaction
	if err := w.PutDecision(ctx, odd, []spec.EventPut{{Event: ev("e1", "PreToolUse")}}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("an odd outcome: %v, want a refused row", err)
	}
	if e, n := count(); e != 0 || n != 0 {
		t.Errorf("the refusals left %d events and %d decisions, want none", e, n)
	}
	for range 2 {
		before := w.commits.Load()
		if err := w.PutDecision(ctx, d, []spec.EventPut{{Event: ev("e1", "PreToolUse")}, {Event: large, Payload: payload}}); err != nil {
			t.Fatal(err)
		}
		if n := w.commits.Load() - before; n != 1 {
			t.Errorf("a decision and its events took %d transactions, want 1", n)
		}
		if e, n := count(); e != 2 || n != 1 {
			t.Errorf("%d events and %d decisions, want 2 and 1", e, n)
		}
	}
}

// An allow that was too late for its hook becomes a deny; any other row,
// and an id with none, is left as it is.
//
// What it costs when this fails: the record says a refused call was allowed.
func TestALateAllowIsDenied(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	for id, outcome := range map[string]string{"q1": spec.DecisionAllow, "q2": spec.DecisionUnread} {
		if err := w.PutDecision(ctx, spec.Decision{ID: id, Project: "acme", Machine: "box", Outcome: outcome, Asked: at0(t)}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"q1", "q2", "q3"} {
		if err := w.DenyDecision(ctx, spec.Decision{ID: id, Project: "acme", Machine: "box", Asked: at0(t)}); err != nil {
			t.Fatal(err)
		}
	}
	var got string
	if err := w.s.db.QueryRowContext(ctx, `SELECT string_agg(id || ' ' || outcome, ', ' ORDER BY id) FROM decisions`).Scan(&got); err != nil || got != "q1 deny, q2 unread" {
		t.Errorf("%q (%v), want q1 deny, q2 unread", got, err)
	}
}

// An allow denied too late is a deny line on its machine's chain after its
// allow line, in the row's transaction, about the agent that asked; denying
// it again, or a row that is not an allow, adds none.
//
// What it costs when this fails: the ledger says allow for a call its hook
// refused, and only the row says otherwise.
func TestALateDenyIsALineAfterItsAllow(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	allow := spec.Decision{ID: "q1", Project: "acme", Machine: "box", Agent: "builder-2", Rule: "gate",
		Outcome: spec.DecisionAllow, Asked: at, Decided: at.Add(time.Second)}
	waits := spec.Decision{ID: "q2", Project: "acme", Machine: "box", Outcome: spec.DecisionUnread, Asked: at.Add(time.Minute)}
	for _, d := range []spec.Decision{allow, waits} {
		if err := w.PutDecision(t.Context(), d, nil); err != nil {
			t.Fatal(err)
		}
	}
	deny := allow
	deny.Outcome, deny.Decided = spec.DecisionDeny, at.Add(6*time.Second)
	notAllow := waits
	notAllow.Decided = at.Add(2 * time.Minute)
	for _, d := range []spec.Decision{deny, deny, notAllow} {
		if err := w.DenyDecision(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	lines := chainOf(t, w)
	got, want := said(lines), []string{"box 1 decision: allow q1", "box 2 decision: unread q2", "box 3 decision: deny q1"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the chain holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if lines[2].Agent != "builder-2" || !lines[2].At.Equal(deny.Decided) {
		t.Errorf("the deny line is %+v, want builder-2's at its denial", lines[2])
	}
	var outcome string
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT outcome FROM decisions WHERE id = 'q1'`).Scan(&outcome); err != nil || outcome != spec.DecisionDeny {
		t.Errorf("q1's row says %q (%v), want deny", outcome, err)
	}
}

// A decision that is not a whole row, or whose outcome the record does not
// know, is refused and writes nothing, not even its source.
//
// What it costs when this fails: a row no reader can find again.
func TestADecisionThatIsNotARowIsRefused(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	whole := spec.Decision{ID: "q1", Project: "acme", Machine: "box", Outcome: spec.DecisionAllow, Asked: at0(t)}
	for name, spoil := range map[string]func(*spec.Decision){
		"no id":       func(d *spec.Decision) { d.ID = "" },
		"no project":  func(d *spec.Decision) { d.Project = "" },
		"no machine":  func(d *spec.Decision) { d.Machine = "" },
		"no time":     func(d *spec.Decision) { d.Asked = time.Time{} },
		"odd outcome": func(d *spec.Decision) { d.Outcome = "maybe" },
	} {
		d := whole
		spoil(&d)
		if err := w.PutDecision(ctx, d, nil); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("%s: %v, want a refused row", name, err)
		}
	}
	var n int
	if err := w.s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM decisions) + (SELECT count(*) FROM sources)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("the refusals left %d rows (%v), want none", n, err)
	}
}

// A decision is a line on its machine's chain, in its row's transaction:
// its outcome and the question's id, about the agent that asked, at when
// it was decided, or asked for one that waits. The same question put
// again adds none.
//
// What it costs when this fails: a guard's answer that the ledger's chain
// never holds, or a hook that asks again adds a line for an answer given
// once.
func TestADecisionIsOneLineOnItsChain(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	deny := spec.Decision{ID: "q1", Project: "acme", Machine: "box", Agent: "builder-2", Rule: "gate",
		Outcome: spec.DecisionDeny, Asked: at, Decided: at.Add(time.Second)}
	waits := spec.Decision{ID: "q2", Project: "acme", Machine: "box", Outcome: spec.DecisionUnread, Asked: at.Add(time.Minute)}
	for _, d := range []spec.Decision{deny, deny, waits} {
		if err := w.PutDecision(t.Context(), d, nil); err != nil {
			t.Fatal(err)
		}
	}
	lines := chainOf(t, w)
	got, want := said(lines), []string{"box 1 decision: deny q1", "box 2 decision: unread q2"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the chain holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if lines[0].Agent != "builder-2" || !lines[0].At.Equal(deny.Decided) || lines[1].Agent != "" || !lines[1].At.Equal(waits.Asked) {
		t.Errorf("the lines are %+v, want builder-2's at its decision and none's at its question", lines)
	}
}

// A note that answers an ask is kept as that question's decision as it is
// held: kind answer, by its sender, asked when the ask's first notice was
// made, decided as it was sent, its text by digest and the opinion it took,
// with one line on the chain about the asker. A second answer to the same
// ask is held as a note and decides nothing.
//
// What it costs when this fails: a question decided at the top of the chain
// while nobody watched leaves no record that it was, or a second answer
// rewrites the first.
func TestAnAnswerIsKeptAsItsQuestionsDecision(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	ctx := t.Context()
	at := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	ask := "builder-2|ask|2026-12-08T03:00:00Z"
	if err := w.AddNotice(ctx, spec.Notice{Project: "acme", Ask: ask, Step: 2, Channel: "push", Kind: "ask", To: "operator",
		Agent: "builder-2", Text: "builder-2 is waiting on a person", State: spec.NoticeCut, Due: at, Created: at}); err != nil {
		t.Fatal(err)
	}
	answer := spec.HeldNote{Project: "acme", Machine: "box", Agent: "builder-2",
		ID: "send-1", At: at.Add(time.Hour), From: "shop-lead", Text: "take the second", Decides: ask, Opinion: "arch"}
	second := answer
	second.ID, second.Text, second.From, second.Opinion = "send-2", "take the first", "hub", ""
	for _, n := range []spec.HeldNote{answer, answer, second} {
		if err := w.HoldNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	var row string
	if err := w.s.db.QueryRowContext(ctx, `SELECT concat_ws(' ', id, kind, "by", outcome, strftime(asked_at AT TIME ZONE 'UTC', '%H:%M'),
		strftime(decided_at AT TIME ZONE 'UTC', '%H:%M'), opinion, digest = sha256('take the second')) FROM decisions`).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if want := "answer:" + ask + " answer shop-lead answered 03:00 04:00 arch true"; row != want {
		t.Errorf("the decisions hold %q, want the one answer %q", row, want)
	}
	lines := chainOf(t, w)
	if got := said(lines); len(got) != 1 || got[0] != "box 1 decision: answered "+ask || lines[0].Agent != "builder-2" {
		t.Errorf("the chain holds %v (%+v), want one answered line about builder-2", got, lines)
	}
	held, err := w.HeldNotes(ctx, "acme", "box", "builder-2")
	if err != nil || len(held) != 2 {
		t.Errorf("builder-2's inbox holds %d notes (%v), want both answers", len(held), err)
	}
}
