package watch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/notice"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Deps are what a round reaches: the clock, the operator's channel, the
// agents' inboxes, the events' record, the record of CI waits, and the fleet's
// notices with the roster's [notify], which remember who was told and
// route a finding to a person.
type Deps struct {
	Now      func() time.Time
	Notifier spec.Notifier
	// Dirs is skein's folders, which hold the agents' inboxes and the unsent events.
	Dirs paths.Dirs
	// Waits is the record a told wait is removed from.
	Waits  spec.WaitRecord
	Post   func(ctx context.Context, d paths.Dirs, project, agent string, n spec.InboxNote) error
	Record func(d paths.Dirs, e spec.SpoolEvent) error
	// Notices are the fleet's notice rows, which skein-engine keeps: the
	// memory of who was told what. nil is no engine.
	Notices spec.Notices
	// Notify is the roster's [notify]: its routes are the only way a
	// finding reaches a person, and nil routes none.
	Notify *formation.Notify
	// Ledger takes the line a told item budget writes, budget.warned; nil
	// writes none.
	Ledger spec.LedgerAppender
	// Unattended is a phase nobody watches, and Tell the notice kinds its
	// state still sends a person: any other is held from the operator, and
	// its lead is told as ever (notice.Round).
	Unattended bool
	Tell       []string
	// Only is a round that read nothing but its findings, a round of the
	// fleet that failed: it tells them and closes no notice of anything
	// else, which it could not see.
	Only bool
	// ContextUnread names the agents whose context, or state, the round did not read:
	// it finds no warning of theirs, and closes none.
	ContextUnread map[string]bool
	// QuietUnread names the agents whose folder the round left unread
	// (Quiet): as ContextUnread, for their quiet notices.
	QuietUnread map[string]bool
}

// Delivering is d with the fleet's own delivery, as the build wired it: a
// finding's note posted to its lead's inbox (spec.WiredInbox), and its event
// recorded and given to events (spec.SpoolAppend), nil events leaving it
// unsent; each is refused by name where nothing is wired.
// This package imports neither store.
func Delivering(ctx context.Context, events spec.EngineEvents, d Deps) Deps {
	d.Post = func(ctx context.Context, dirs paths.Dirs, project, agent string, n spec.InboxNote) error {
		in, err := spec.WiredInbox()
		if err != nil {
			return err
		}
		return in.Post(ctx, dirs.State, project, agent, n)
	}
	d.Record = func(dirs paths.Dirs, e spec.SpoolEvent) error { return spec.SpoolAppend(ctx, dirs.State, events, e) }
	if l, err := spec.WiredLedger(d.Dirs.State); err == nil {
		d.Ledger = l
	}
	return d
}

// A Sent is one notice a round delivered, or failed to.
type Sent struct {
	Finding Finding `json:"finding"`
	To      string  `json:"to"` // the agent's name, or the notifier's
	Err     string  `json:"err,omitempty"`
}

// Logged is the To of a notice kept as a record and posted to no one: a
// note held asks nothing of its lead or its sender, since skein delivers it
// itself, so it is an event in the record, which status and the
// morning report read, and never a hook message that forces a turn.
const Logged = "the record"

// Round tells each finding once per episode, as the notice decision says
// (internal/domain/notice): to its lead and its senders as a message,
// whatever the routes, since telling an agent is not telling a person; a
// held note kept as a record and posted to no one; and to a person only
// where the roster's [notify] routes it, a finding past its threshold
// (Operator) as an ask and any other as info. A send that fails is tried
// again after a wait that doubles. The fleet's notice rows remember who was
// told: with them unread, as with no engine, nothing is told, the error
// says so, and the next round tells what this one could not. A wait whose
// agents have all been told is removed from the record.
func Round(ctx context.Context, project string, findings []Finding, d Deps) ([]Sent, error) {
	if d.Notices == nil {
		return nil, fmt.Errorf("no notices are wired, so none is told: %w", spec.ErrEngineDown)
	}
	now := d.Now()
	findings = oneRedRunNote(findings)
	byKey := map[string]Finding{}
	asks := make([]notice.Ask, 0, len(findings))
	for _, f := range findings {
		byKey[f.Key()] = f
		asks = append(asks, ask(f, now))
	}
	var out []Sent
	var failed []error
	r := notice.Round{Project: project, Notify: d.Notify, Now: now, Asks: asks, Store: d.Notices, Unattended: d.Unattended, Tell: d.Tell,
		Keep: func(n spec.Notice) bool {
			return d.Only || kept(n.Ask, findings, now) || unreadOf(n.Ask, ContextNear, d.ContextUnread) || unreadOf(n.Ask, ContextStuck, d.ContextUnread) || toldStuck(n, now) || unreadOf(n.Ask, QuietOnLive, d.QuietUnread)
		},
		Send: func(ctx context.Context, rows []spec.Notice, text string) error {
			err := send(ctx, project, rows, text, findingOf(rows[0], byKey), d)
			if err != nil {
				failed = append(failed, err)
			}
			for _, n := range rows {
				s := Sent{Finding: findingOf(n, byKey), To: sentTo(n, d)}
				if err != nil {
					s.Err = err.Error()
				}
				out = append(out, s)
			}
			return err
		}}
	res, err := r.Run(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range findings {
		out = append(out, endWait(ctx, project, f, res.Rows, d)...)
	}
	warned(ctx, project, out, now, d)
	for _, s := range out {
		if d.Record != nil {
			_ = d.Record(d.Dirs, spec.SpoolEvent{TS: now, Project: project, Agent: s.Finding.Agent, Kind: spec.SpoolNotified, Src: "reconcile", //nolint:errcheck // a record of a notice; the notices are the truth
				Data: notifiedData(s)})
		}
	}
	// A send that failed is said in its Sent, and tried again: only what
	// else went wrong, a row that could not be written, is the error.
	var errs []error
	for _, e := range res.Errs {
		if !slices.ContainsFunc(failed, func(f error) bool { return errors.Is(e, f) }) {
			errs = append(errs, e)
		}
	}
	return out, errors.Join(errs...)
}

// ask is f as the notice decision takes it: an ask once f is past its
// threshold, info before, posted to its lead and senders, or, for a held
// note, kept as a record where it has someone it would have been told to.
func ask(f Finding, now time.Time) notice.Ask {
	kind := formation.NoticeInfo
	if f.Operator {
		kind = formation.NoticeAsk
	}
	a := notice.Ask{Key: f.Key(), Agent: f.Agent, Lead: f.Lead, Kind: kind, Text: f.Line(now), NoPerson: f.Kind == ItemBudget}
	if f.Kind == ContextNear || f.Kind == ContextStuck {
		a.NoPerson = true // nobody further up than the agent's lead hears of it
	}
	if f.Kind == TurnContinue || f.Kind == TurnResumed {
		// the agent's own continue: its text is the prompt, and no person
		// is routed it
		a.Text, a.Own = f.Detail, true
	}
	switch f.Kind {
	case NoteHeld:
		a.Record = f.Lead != "" || len(f.Senders) > 0
	case TurnLimited:
		// a limit's reset, kept for the round that continues it, told to
		// no one
		a.Record, a.Own = true, true
	default:
		a.Agents = f.told()
	}
	if f.Kind == Question || f.Kind == Refused {
		// kept as a record whoever it is told to: the top of a chain has
		// no lead, and its question is still kept
		a.Record = true
	}
	return a
}

// kept is whether the rows of the ask key stay open though no finding of
// this round is it. A lead's idle is one: its finding is gone while the
// lead takes a turn, the notice's own among them, and the team's wait it
// told of may still stand, so its rows stay until the lead idles again. A
// CI run's is another, for CIWindow: a round that reads no forge finds none.
func kept(key string, findings []Finding, now time.Time) bool {
	if ciKept(key, now) || budgetKept(key) || questionKept(key) || refusedKept(key, now) || shareKept(key, now) || deafKept(key, now) {
		return true
	}
	agent, rest, ok := strings.Cut(key, "|")
	if !ok || !strings.HasPrefix(rest, IdleLead+"|") {
		return false
	}
	for _, f := range findings {
		if f.Kind == IdleLead && f.Agent == agent {
			return false
		}
	}
	return true
}

// toldStuck is whether n is a lead's ContextStuck note sent within
// contextQuiet: it stays open past a compaction, so the next climb's is not
// told.
func toldStuck(n spec.Notice, now time.Time) bool {
	_, rest, ok := strings.Cut(n.Ask, "|")
	return ok && strings.HasPrefix(rest, ContextStuck+"|") && n.State == spec.NoticeSent && now.Sub(n.Created) < contextQuiet
}

// unreadOf is whether the ask key is an agent's finding of kind and the
// round did not read what that kind is found from: finding none says nothing
// of it, so its rows stay until a round reads it.
func unreadOf(key, kind string, unread map[string]bool) bool {
	agent, rest, ok := strings.Cut(key, "|")
	return ok && strings.HasPrefix(rest, kind+"|") && unread[agent]
}

// noteID names the note that tells rows: the same for the same rows however
// often they are sent, so a note posted whose row was then not written is
// not held twice, and another once a send of theirs is recorded.
func noteID(rows []spec.Notice) string {
	var told []byte
	for _, n := range rows {
		told = fmt.Appendf(told, "%q %d %q %q %d %d\n", n.Ask, n.Step, n.Channel, n.To, n.Due.Unix(), n.Attempts)
	}
	sum := sha256.Sum256(told)
	return "notice-" + hex.EncodeToString(sum[:16])
}

// send sends text, the lines of rows, of f, through their channel: an
// agent's inbox, with what skein does about it after a message's line, the
// operator's push, or, for a record, nowhere.
func send(ctx context.Context, project string, rows []spec.Notice, text string, f Finding, d Deps) error {
	n := rows[0]
	switch n.Channel {
	case notice.ChannelRecord:
		return nil
	case formation.ChannelInbox:
		from := n.Agent
		switch {
		case f.Kind == TurnContinue || f.Kind == TurnResumed:
			from = "skein"
		case n.Step == 0:
			text += then(f)
		}
		return d.Post(ctx, d.Dirs, project, n.To, spec.InboxNote{ID: noteID(rows), At: d.Now(), From: from, Text: text})
	case formation.ChannelPush:
		if d.Notifier == nil {
			return errors.New(spec.NoticeNoChannel)
		}
		priority := 4
		if n.Kind == formation.NoticeInfo {
			priority = 3
		}
		note := spec.Note{Title: project + ": " + n.Agent + " " + f.Kind, Body: text, Priority: priority, Tags: []string{"skein", strings.ReplaceAll(f.Kind, " ", "-")}}
		_, err := d.Notifier.Send(ctx, spec.Route{}, note, nil)
		return err
	}
	return fmt.Errorf("no channel %q: skein sends through %s", n.Channel, strings.Join(formation.NotifyChannels(), " and "))
}

// then is what skein does about f, said after its line to an agent.
func then(f Finding) string {
	if f.Kind == ContextNear || f.Kind == ContextStuck {
		return "" // its line says what to do, and it goes no further up
	}
	if isCI(f.Kind) {
		return ". skein tells you and acts on nothing: read the run and carry on."
	}
	return ". skein tells you and acts on nothing: look, answer it, or take it up the ladder."
}

// findingOf is the finding of n's ask, or, for a row kept past its
// finding, one that names its agent.
func findingOf(n spec.Notice, byKey map[string]Finding) Finding {
	if f, ok := byKey[n.Ask]; ok {
		return f
	}
	return Finding{Agent: n.Agent}
}

// sentTo is who a send of n reached, as a Sent names it.
func sentTo(n spec.Notice, d Deps) string {
	switch {
	case n.Channel == notice.ChannelRecord:
		return Logged
	case n.Channel == formation.ChannelPush && d.Notifier != nil:
		return d.Notifier.Name()
	}
	return n.To
}

// endWait removes the wait f answers once every agent it is for has been
// told, as rows says, and says in a Sent when the record could not be
// changed: the wait stays and is removed next round, its rows keeping it
// from being told twice.
func endWait(ctx context.Context, project string, f Finding, rows []spec.Notice, d Deps) []Sent {
	if f.Wait == nil {
		return nil
	}
	told := map[string]bool{}
	for _, n := range rows {
		if n.Ask == f.Key() && n.Step == 0 && n.Channel == formation.ChannelInbox && n.State == spec.NoticeSent {
			told[n.To] = true
		}
	}
	for _, to := range f.told() {
		if !told[to] {
			return nil
		}
	}
	if err := d.Waits.RemoveWait(ctx, project, *f.Wait); err != nil {
		return []Sent{{Finding: f, To: "the record of waits", Err: err.Error()}}
	}
	return nil
}

// notifiedData is the record of s: its finding's kind, start and words, who
// it went to and why it failed, and the reset a limit's record keeps.
func notifiedData(s Sent) map[string]any {
	d := map[string]any{"finding": s.Finding.Kind, "since": s.Finding.Since, "detail": s.Finding.Detail, "to": s.To, "err": s.Err}
	if !s.Finding.Until.IsZero() {
		d["until"] = s.Finding.Until
	}
	return d
}
