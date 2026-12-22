// Package notice is the one place that decides a person is told once: who,
// through which channel and when, from skein.toml's [notify] routes. A
// round reads the open notice rows, the memory of what was sent, closes
// those whose ask is gone, adds the rows a new ask or an escalation needs,
// one per channel, and sends each row whose time has come: an info notice
// held for the digest span goes out with the others of that span as one,
// and inside the quiet span a kind that is not urgent waits for its end.
// A second row for an ask, step and channel is refused by the store, so an
// ask raised in two rounds is one row and one send.
package notice

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/governance/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// An Ask is something open this round that a person may be told of: its
// key, the agent it is about and that agent's lead ("" for none), its
// notice kind (info, ask or approval) and the line that tells of it.
//
// Agents are the agents it is posted to as a message, whatever the routes
// say, since telling an agent is not telling a person: each gets a row at
// step 0, through its inbox, due at once. Record keeps it as a row at step
// 0 posted to no one (ChannelRecord), so the sender records it once. Own
// is told to its Agents alone, never routed to a person: a failed turn's
// continue to the agent itself.
type Ask struct {
	Key, Agent, Lead, Kind, Text string
	Agents                       []string
	Record, Own                  bool
	// NoPerson keeps the ask to its Agents and its record: no route of
	// [notify] carries it to a person, whatever its kind.
	NoPerson bool
}

// ChannelRecord is the channel of an ask kept as a record and posted to no
// one: its sender writes the record and sends nothing.
const ChannelRecord = "record"

// A Sender sends text, the rows' lines as their channel may carry them, to
// their To through their Channel: one row, or an info digest's several,
// which share both.
type Sender func(ctx context.Context, rows []spec.Notice, text string) error

// A Round is one round's input: the fleet, its [notify], the time, read in
// the location its quiet span is, the asks open now, the rows and the
// sender. Keep, where set, keeps a row open though its ask is gone this
// round: an ask whose finding comes and goes within one episode.
//
// Unattended is a phase nobody watches, and Tell the notice kinds its
// [states.<name>] tell still sends a person then: a row to the operator of
// any other kind is cut (spec.NoticeCut), and held again once attended. A
// message to an agent, a lead among them, is never held so.
type Round struct {
	Project    string
	Notify     *formation.Notify
	Now        time.Time
	Asks       []Ask
	Store      spec.Notices
	Send       Sender
	Keep       func(spec.Notice) bool
	Unattended bool
	Tell       []string
}

// A Result is what a round did: rows added, sends made (a digest is one),
// rows closed, what went wrong without stopping it, and the rows left open,
// as the round wrote them.
type Result struct {
	Added, Sent, Closed int
	Errs                []error
	Rows                []spec.Notice
}

// Run runs the round. Rows that can't be read stop it before anything is
// sent: with no memory of what went, a send could be a second one.
func (r Round) Run(ctx context.Context) (Result, error) {
	var res Result
	open, err := r.Store.OpenNotices(ctx, r.Project)
	if err != nil {
		return res, fmt.Errorf("the notices can't be read, so none is sent: %w", err)
	}
	live := map[string]bool{}
	for _, a := range r.Asks {
		live[a.Key] = true
	}
	rows, parked := r.closeGone(ctx, open, live, &res)
	for _, a := range r.Asks {
		steps := []func(context.Context, Ask, []spec.Notice) ([]spec.Notice, []error){r.messages, r.add}
		if a.Own {
			steps = steps[:1]
		}
		for _, add := range steps {
			added, errs := add(ctx, a, rows)
			rows = append(rows, added...)
			res.Added += len(added)
			res.Errs = append(res.Errs, errs...)
		}
	}
	sent, errs := r.sendDue(ctx, rows)
	res.Sent += sent
	res.Errs = append(res.Errs, errs...)
	res.Errs = append(res.Errs, r.settle(ctx, parked, deliveredAt(rows))...)
	res.Rows = rows
	return res, nil
}

// closeGone closes the rows of open whose ask is not live and that Keep
// does not keep, and returns the rows left open and those parked: a failed
// notice to the operator whose ask is gone, kept failed and sent no more
// until one is delivered after it (failedToOperator).
func (r Round) closeGone(ctx context.Context, open []spec.Notice, live map[string]bool, res *Result) (rows, parked []spec.Notice) {
	delivered := deliveredAt(open)
	for _, n := range open {
		switch {
		case live[n.Ask] || r.Keep != nil && r.Keep(n):
			rows = append(rows, r.reopen(ctx, n, res))
		case failedToOperator(n) && n.Tried.After(delivered):
			parked = append(parked, r.park(ctx, n, res))
		default:
			r.close(ctx, n, res)
		}
	}
	return rows, parked
}

// reopen is n open again: a parked row whose ask is back is tried again.
func (r Round) reopen(ctx context.Context, n spec.Notice, res *Result) spec.Notice {
	if failedToOperator(n) && !n.Closed.IsZero() {
		n.Closed = time.Time{}
		res.Errs = appendErr(res.Errs, r.Store.PutNotice(ctx, n))
	}
	return n
}

// park is n parked, its Closed set the first round its ask is gone.
func (r Round) park(ctx context.Context, n spec.Notice, res *Result) spec.Notice {
	if n.Closed.IsZero() {
		n.Closed = r.Now
		res.Errs = appendErr(res.Errs, r.Store.PutNotice(ctx, n))
		res.Closed++
	}
	return n
}

// close closes n. A parked row keeps the time its ask went, and was
// counted then.
func (r Round) close(ctx context.Context, n spec.Notice, res *Result) {
	wasParked := failedToOperator(n) && !n.Closed.IsZero()
	n.State = spec.NoticeClosed
	if !wasParked {
		n.Closed = r.Now
	}
	if err := r.Store.PutNotice(ctx, n); err != nil {
		res.Errs = append(res.Errs, err)
		return
	}
	if !wasParked {
		res.Closed++
	}
}

// failedToOperator is whether n is a notice to the operator whose last try
// failed. One whose ask is gone stays failed, its Closed set and sent no
// more, until a later notice to the operator is delivered: a closed ask
// does not mend the channel, and the failing line holds (spec.FailingOf).
func failedToOperator(n spec.Notice) bool {
	return n.To == spec.NoticeToOperator && n.State == spec.NoticeFailed
}

// deliveredAt is when rows last delivered a notice to the operator, zero
// for never.
func deliveredAt(rows []spec.Notice) time.Time {
	var at time.Time
	for _, n := range rows {
		if n.To == spec.NoticeToOperator && n.State == spec.NoticeSent && n.Sent.After(at) {
			at = n.Sent
		}
	}
	return at
}

// settle closes each parked row tried before delivered: a notice to the
// operator went after it, so the channel works again.
func (r Round) settle(ctx context.Context, parked []spec.Notice, delivered time.Time) []error {
	var errs []error
	for _, n := range parked {
		if n.Tried.After(delivered) {
			continue
		}
		n.State = spec.NoticeClosed
		errs = appendErr(errs, r.Store.PutNotice(ctx, n))
	}
	return errs
}

// appendErr is errs with err, where there is one.
func appendErr(errs []error, err error) []error {
	if err != nil {
		return append(errs, err)
	}
	return errs
}

// messages adds a's rows at step 0 that rows lacks: one per agent it is
// posted to, through its inbox, and its record. Quiet and digest are a
// person's, so they are due at once. An ask while unattended tells them
// how to decide it (DecideLine).
func (r Round) messages(ctx context.Context, a Ask, rows []spec.Notice) ([]spec.Notice, []error) {
	have := map[noticeKey]bool{}
	for _, n := range rows {
		have[keyOf(n)] = true
	}
	type to struct{ who, channel string }
	var tos []to
	for _, ag := range a.Agents {
		tos = append(tos, to{ag, formation.ChannelInbox})
	}
	if a.Record {
		tos = append(tos, to{ChannelRecord, ChannelRecord})
	}
	var added []spec.Notice
	var errs []error
	text := a.Text
	if r.Unattended && a.Kind == formation.NoticeAsk {
		text += " " + DecideLine(a.Agent, a.Key)
	}
	for _, t := range tos {
		n := spec.Notice{Project: r.Project, Ask: a.Key, Step: 0, Channel: t.channel, Kind: a.Kind, To: t.who,
			Agent: a.Agent, Text: text, State: spec.NoticeHeld, Due: r.Now, Created: r.Now}
		if have[keyOf(n)] {
			continue
		}
		if err := r.put(ctx, n); err != nil {
			errs = append(errs, err)
			continue
		}
		added = append(added, n)
	}
	return added, errs
}

// DecideLine is what an agent told of agent's ask, key, while nobody
// watches is to answer it with: the answer goes to agent as a note and is
// kept as the ask's decision.
func DecideLine(agent, key string) string {
	return fmt.Sprintf("No person is asked: decide it with %s %s %s \"<answer>\" --decides %q --apply (add --opinion <agent> if one gave it).",
		names.Tool, names.Send, agent, key)
}

// routes are the routes that carry kind, in the roster's order: its steps.
func (r Round) routes(kind string) []formation.NotifyRoute {
	if r.Notify == nil {
		return nil
	}
	var out []formation.NotifyRoute
	for _, rt := range r.Notify.Routes {
		if slices.Contains(rt.Kinds, kind) {
			out = append(out, rt)
		}
	}
	return out
}

// add adds a's rows for its next step: step 1 when it has none of its
// kind, and the step after its latest once that step's escalate has
// passed. An ask that was info and is now an ask climbs the ask's routes
// from the first, skipping a row it was told as info, and an ask about an
// agent with no lead passes over each route to its lead.
func (r Round) add(ctx context.Context, a Ask, rows []spec.Notice) ([]spec.Notice, []error) {
	if a.NoPerson {
		return nil, nil
	}
	routes := r.routes(a.Kind)
	// the top of a chain has no lead: a step to its lead is passed over,
	// at once, to the route after it
	leadless := func(i int) bool { return routes[i].To == formation.ToLead && a.Lead == "" }
	step, since, have := latest(a, rows)
	for step < len(routes) {
		if step > 0 && !leadless(step-1) && !r.escalated(routes[step-1], since) {
			return nil, nil
		}
		for step < len(routes) && leadless(step) {
			step++
		}
		if step == len(routes) {
			break
		}
		rows, told, err := r.step(a, step, routes[step], have)
		if err != nil {
			return nil, []error{err}
		}
		step++
		if len(rows) == 0 {
			since = told // every row of this step was told while the ask was of another kind
			continue
		}
		return r.putAll(ctx, rows)
	}
	return nil, nil
}

// latest is a's latest step among rows of its kind and when that step was
// made, and every row by its key.
func latest(a Ask, rows []spec.Notice) (int, time.Time, map[noticeKey]spec.Notice) {
	step, since := 0, time.Time{}
	have := map[noticeKey]spec.Notice{}
	for _, n := range rows {
		have[keyOf(n)] = n
		if n.Ask == a.Key && n.Kind == a.Kind && n.Step >= step {
			if n.Step > step {
				since = n.Created
			}
			step = n.Step
		}
	}
	return step, since, have
}

// escalated is whether rt's escalate has passed since its step was made.
func (r Round) escalated(rt formation.NotifyRoute, since time.Time) bool {
	esc, ok := formation.ParseDuration(rt.Escalate)
	return ok && !r.Now.Before(since.Add(esc))
}

// putAll puts each of rows, and is those it put and why the others were
// not.
func (r Round) putAll(ctx context.Context, rows []spec.Notice) ([]spec.Notice, []error) {
	var added []spec.Notice
	var errs []error
	for _, n := range rows {
		if err := r.put(ctx, n); err != nil {
			errs = append(errs, err)
			continue
		}
		added = append(added, n)
	}
	return added, errs
}

// step is a's rows for routes' step (from 0) through rt that have holds
// none of, and, where it holds them all, when the latest was made.
func (r Round) step(a Ask, step int, rt formation.NotifyRoute, have map[noticeKey]spec.Notice) ([]spec.Notice, time.Time, error) {
	to := rt.To
	if to == formation.ToLead {
		to = a.Lead
	}
	if to == "" {
		return nil, time.Time{}, fmt.Errorf("%s: %s has no lead to tell", a.Key, a.Agent)
	}
	var out []spec.Notice
	var told time.Time
	for _, ch := range rt.Channels {
		n := spec.Notice{Project: r.Project, Ask: a.Key, Step: step + 1, Channel: ch, Kind: a.Kind, To: to,
			Agent: a.Agent, Text: a.Text, State: spec.NoticeHeld, Due: r.due(a.Kind), Created: r.Now}
		if old, ok := have[keyOf(n)]; ok {
			if old.Created.After(told) {
				told = old.Created
			}
			continue
		}
		out = append(out, n)
	}
	return out, told, nil
}

// put adds n, a row no open row holds the key of. Where a closed row holds
// it, the ask closed and came back, a new episode, so that row is opened
// again as n; it keeps its first line and time, and so a step after it
// escalates from when the ask was first told.
func (r Round) put(ctx context.Context, n spec.Notice) error {
	err := r.Store.AddNotice(ctx, n)
	if errors.Is(err, spec.ErrNoticeExists) {
		return r.Store.PutNotice(ctx, n)
	}
	return err
}

// due is when a notice of kind raised now goes: now, the end of its digest
// span for info, and no earlier than the quiet span's end for a kind that
// is not urgent inside it.
func (r Round) due(kind string) time.Time {
	n := r.Notify
	at := r.Now
	if d, ok := formation.ParseDuration(n.Digest); ok && kind == formation.NoticeInfo {
		at = r.Now.Truncate(d).Add(d)
	}
	if end, quiet := quietEnd(n.Quiet, r.Now); quiet && !slices.Contains(n.UrgentKinds(), kind) && end.After(at) {
		at = end
	}
	return at
}

// quietEnd is when the quiet span now is inside ends, and whether now is
// inside it.
func quietEnd(span string, now time.Time) (time.Time, bool) {
	from, to, ok := formation.ParseQuiet(span)
	if !ok {
		return time.Time{}, false
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	tod := now.Sub(midnight)
	inside := from <= tod && tod < to
	if from > to {
		inside = tod >= from || tod < to
	}
	if !inside {
		return time.Time{}, false
	}
	end := midnight.Add(to)
	if !end.After(now) {
		end = end.AddDate(0, 0, 1)
	}
	return end, true
}

// sendDue sends every row held or failed whose time has come: the info
// rows for one recipient on one channel as one digest, every other row on
// its own. A failed send is tried again after a wait that doubles.
func (r Round) sendDue(ctx context.Context, rows []spec.Notice) (int, []error) {
	sent := 0
	errs := r.markCut(ctx, rows)
	at := map[noticeKey]int{}
	for i, n := range rows {
		at[keyOf(n)] = i
	}
	for _, b := range r.batches(rows) {
		ok, berrs := r.sendBatch(ctx, b, rows, at)
		errs = append(errs, berrs...)
		if ok {
			sent++
		}
	}
	return sent, errs
}

// markCut puts each row that waits while the phase is unattended into cut,
// and each cut row that no longer waits back to held, in rows and the store.
func (r Round) markCut(ctx context.Context, rows []spec.Notice) []error {
	var errs []error
	for i, n := range rows {
		state := n.State
		switch {
		case r.cut(n):
			state = spec.NoticeCut
		case n.State == spec.NoticeCut:
			state = spec.NoticeHeld
		}
		if state == n.State {
			continue
		}
		n.State = state
		if err := r.Store.PutNotice(ctx, n); err != nil {
			errs = append(errs, err)
			continue
		}
		rows[i] = n
	}
	return errs
}

// sendBatch sends b as one message and keeps each of its rows, sent or
// failed, in the store and in rows at its index. A failed send is tried
// again after a wait that doubles. It is one act of ctx's step: a round left
// behind sends nothing, and what it had begun to send has its rows, so the
// next round does not send it again.
func (r Round) sendBatch(ctx context.Context, b, rows []spec.Notice, at map[noticeKey]int) (sent bool, errs []error) {
	err := step.Act(ctx, func(ctx context.Context) error {
		sent, errs = r.sendAndKeep(ctx, b, rows, at)
		return nil
	})
	return sent, appendErr(errs, err)
}

// sendAndKeep is sendBatch's act. The rows are kept though ctx ended as b was
// sent: it went.
func (r Round) sendAndKeep(ctx context.Context, b, rows []spec.Notice, at map[noticeKey]int) (bool, []error) {
	var errs []error
	text, err := r.text(b)
	if err == nil {
		err = r.Send(ctx, b, text)
	}
	kept := context.WithoutCancel(ctx)
	for _, n := range b {
		n.Attempts, n.Tried = n.Attempts+1, r.Now
		if err != nil {
			n.State, n.Err, n.Due = spec.NoticeFailed, err.Error(), r.Now.Add(time.Minute<<min(n.Attempts-1, 6))
			if n.Failing.IsZero() {
				n.Failing = r.Now
			}
		} else {
			n.State, n.Err, n.Sent, n.Failing = spec.NoticeSent, "", r.Now, time.Time{}
		}
		if perr := r.Store.PutNotice(kept, n); perr != nil {
			errs = append(errs, perr)
			continue
		}
		rows[at[keyOf(n)]] = n
	}
	if err != nil {
		return false, append(errs, fmt.Errorf("%s to %s through %s: %w", b[0].Ask, b[0].To, b[0].Channel, err))
	}
	return true, errs
}

// batches are the rows whose time has come, as sends: each row but a
// route's info on its own, then a route's info rows for one recipient on
// one channel together. A message to an agent is never a digest.
func (r Round) batches(rows []spec.Notice) [][]spec.Notice {
	type group struct{ to, channel string }
	digests := map[group][]spec.Notice{}
	var out [][]spec.Notice
	for _, n := range rows {
		switch {
		case n.State != spec.NoticeHeld && n.State != spec.NoticeFailed || n.Due.After(r.Now):
		case n.Kind == formation.NoticeInfo && n.Step > 0:
			g := group{n.To, n.Channel}
			digests[g] = append(digests[g], n)
		default:
			out = append(out, []spec.Notice{n})
		}
	}
	for _, g := range slices.SortedFunc(maps.Keys(digests), func(a, b group) int {
		return cmp.Or(cmp.Compare(a.to, b.to), cmp.Compare(a.channel, b.channel))
	}) {
		out = append(out, digests[g])
	}
	return out
}

// cut is whether n, held, failed or cut, waits while the phase is
// unattended: a step to the operator, the one person a route names, of a
// kind the state's tell does not list. A step to a lead or an agent, and a
// message at step 0, always go.
func (r Round) cut(n spec.Notice) bool {
	held := n.State == spec.NoticeHeld || n.State == spec.NoticeFailed || n.State == spec.NoticeCut
	return held && r.Unattended && n.Step > 0 && n.To == formation.ToOperator && !slices.Contains(r.Tell, n.Kind)
}

// text is what b's channel carries of b's lines, one per line, as its
// [notify.channel] content allows: the line itself (full), with what must
// not leave taken out (redacted), a digest of it (hash), or only that
// there is a notice about the agent (pointer).
func (r Round) text(b []spec.Notice) (string, error) {
	class := contract.Full
	if c, ok := r.channel(b[0].Channel); ok && c.Content != "" {
		var err error
		if class, err = contract.ParseClass(c.Content); err != nil {
			return "", fmt.Errorf("[notify.channel.%s] content: %w", b[0].Channel, err)
		}
	}
	lines := make([]string, 0, len(b))
	for _, n := range b {
		switch class {
		case contract.Redacted:
			lines = append(lines, redact.Shapes().String(n.Text))
		case contract.Hash:
			sum := sha256.Sum256([]byte(n.Text))
			lines = append(lines, n.Agent+" "+n.Kind+" "+hex.EncodeToString(sum[:6]))
		case contract.Pointer:
			lines = append(lines, "a notice about "+n.Agent+": skein status says more")
		default:
			lines = append(lines, n.Text)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// noticeKey is a row's key in the store.
type noticeKey struct {
	ask, channel, to string
	step             int
}

func keyOf(n spec.Notice) noticeKey { return noticeKey{n.Ask, n.Channel, n.To, n.Step} }

// Check is what is wrong with [notify] that only the notice package reads:
// each channel's content, a content class.
func Check(n *formation.Notify) []error {
	if n == nil {
		return nil
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(n.Channels)) {
		if c := n.Channels[name].Content; c != "" {
			if _, err := contract.ParseClass(c); err != nil {
				errs = append(errs, fmt.Errorf("[notify.channel.%s] content %w", name, err))
			}
		}
	}
	return errs
}

// channel is [notify.channel.<name>], and whether the roster sets it.
func (r Round) channel(name string) (formation.NotifyChannel, bool) {
	if r.Notify == nil {
		return formation.NotifyChannel{}, false
	}
	c, ok := r.Notify.Channels[name]
	return c, ok
}
