package process

// What an agent is told once by the engine itself, since no worker of its
// fleet may be there to: that the fleet is not kept, to its leads, and that
// a run-log line waits, to its writer. Only an agent whose session runs is
// told: a note is never left for one that is parked or stopped, so neither
// notice starts anyone (R1). One not told yet is looked at again each
// toldLook, and status says both meanwhile.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// toldLook is how often the engine looks for something to tell.
	toldLook = time.Minute
	// unkeptAfter is how long a fleet goes unkept before its leads are told:
	// a start hands it over by then.
	unkeptAfter = 3 * time.Minute
	// unkeptAsk is the notice row's ask, and noteChannel and noteKind its
	// channel and kind, as [notify] names them.
	unkeptAsk   = "fleet|not kept"
	noteChannel = "inbox"
	noteKind    = "info"
)

// unkept is a fleet the engine knows and does not own: its roster file, and
// why where its list names it.
type unkept struct{ name, file, why string }

// Refused is why the engine does not own each fleet its list names, by name.
func (f *Fleets) Refused() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for name, u := range f.refused {
		out[name] = u.why
	}
	return out
}

// unkept is each fleet not owned that the list names or a Command gave a
// worker (Reach), by name.
func (f *Fleets) unkept() []unkept {
	f.mu.Lock()
	defer f.mu.Unlock()
	by := maps.Clone(f.refused)
	for name, r := range f.reached {
		by[name] = unkept{name: name, file: r.File, why: by[name].why}
	}
	return slices.SortedFunc(maps.Values(by), func(a, b unkept) int { return cmp.Compare(a.name, b.name) })
}

// tellingOnce tells what is to be told each toldLook until ctx ends. Without
// what it needs it returns at once.
func (f *Fleets) tellingOnce(ctx context.Context, c Config, now func() time.Time) {
	if !hostsHere(c) || c.Alive == nil || c.Leads == nil && c.Lines == nil {
		return
	}
	t := newTeller(f, c, now)
	tick := time.NewTicker(toldLook)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		t.round(ctx)
	}
}

// A teller remembers since when each fleet is unkept, whether its leads are
// all told, and what it said last of each thing it could not do.
type teller struct {
	f     *Fleets
	c     Config
	now   func() time.Time
	since map[string]time.Time
	done  map[string]bool
	said  map[string]string
}

func newTeller(f *Fleets, c Config, now func() time.Time) *teller {
	return &teller{f: f, c: c, now: now, since: map[string]time.Time{}, done: map[string]bool{}, said: map[string]string{}}
}

func (t *teller) round(ctx context.Context) {
	if t.c.Leads != nil {
		t.fleets(ctx)
	}
	if t.c.Lines != nil {
		t.lines(ctx)
	}
}

// failed says err of what once, until it changes.
func (t *teller) failed(what string, err error) {
	why := ""
	if err != nil {
		why = err.Error()
	}
	if why != "" && why != t.said[what] {
		said(t.c.Say)("%s: %s", what, why)
	}
	t.said[what] = why
}

func (t *teller) fleets(ctx context.Context) {
	at, now := t.f.unkept(), map[string]bool{}
	for _, u := range at {
		now[u.name] = true
	}
	kept := func(name string) bool { return !now[name] }
	maps.DeleteFunc(t.since, func(name string, _ time.Time) bool { return kept(name) })
	maps.DeleteFunc(t.done, func(name string, _ bool) bool { return kept(name) })
	for _, u := range at {
		if _, ok := t.since[u.name]; !ok {
			t.since[u.name] = t.now()
		}
		if t.done[u.name] || t.now().Sub(t.since[u.name]) < unkeptAfter {
			continue
		}
		done, err := t.leads(ctx, u)
		t.done[u.name] = done
		t.failed(u.name+"'s leads are not told that it is not kept", err)
	}
}

// leads tells each lead of u whose session runs and who was not told, and is
// whether every one of them is told now. The notice rows remember who was,
// past a restart of the engine; the first round of a worker that keeps the
// fleet closes them, so a fleet let go later is told of again.
func (t *teller) leads(ctx context.Context, u unkept) (bool, error) {
	leads, err := t.c.Leads(u.file)
	if err != nil {
		return false, err
	}
	all := false
	err = t.with(ctx, u.name, func(db FleetDatabase, live map[string]bool) error {
		rows, ok := db.(spec.Notices)
		if !ok {
			return errors.New("its database keeps no notices")
		}
		open, err := rows.OpenNotices(ctx, u.name)
		if err != nil {
			return err
		}
		all = true
		for _, lead := range leads {
			if slices.ContainsFunc(open, func(n spec.Notice) bool { return n.Ask == unkeptAsk && n.To == lead }) {
				continue
			}
			if !live[lead] {
				all = false
				continue
			}
			if err := t.tellLead(ctx, db, rows, u, lead); err != nil {
				return err
			}
		}
		return nil
	})
	return all && err == nil, err
}

// tellLead posts the note to lead and then keeps its row: a row that can't
// be kept leaves the note under the same id, which is held once.
func (t *teller) tellLead(ctx context.Context, db FleetDatabase, rows spec.Notices, u unkept, lead string) error {
	at := t.now().UTC()
	text := reasons.NotKept(u.name, filepath.Dir(u.file), u.why)
	id := fmt.Sprintf("unkept-%s-%d", u.name, t.since[u.name].Unix())
	if err := t.post(ctx, db, u.name, lead, id, text); err != nil {
		return err
	}
	n := spec.Notice{Project: u.name, Ask: unkeptAsk, Channel: noteChannel, Kind: noteKind, To: lead, Agent: "fleet", Text: text,
		State: spec.NoticeSent, Due: at, Created: at, Tried: at, Sent: at, Attempts: 1}
	err := rows.AddNotice(ctx, n)
	if errors.Is(err, spec.ErrNoticeExists) { // closed when the fleet was kept
		return rows.PutNotice(ctx, n)
	}
	return err
}

func (t *teller) lines(ctx context.Context) {
	const what = "a run-log line's writer is not told that it waits"
	lines, err := t.c.Lines.Overdue(t.now())
	errs := []error{err}
	by := map[string][]spec.HeldLine{}
	for _, l := range lines {
		if l.Who != "" {
			by[l.Project] = append(by[l.Project], l)
		}
	}
	for _, project := range slices.Sorted(maps.Keys(by)) {
		errs = append(errs, t.with(ctx, project, func(db FleetDatabase, live map[string]bool) error {
			for _, l := range by[project] {
				if !live[l.Who] {
					continue
				}
				text := fmt.Sprintf("your run-log line of %s is held on this machine and not written: %s. It is kept, and written once it can be; don't send it again: %s",
					l.Since.UTC().Format("15:04Z"), l.Why, l.Text)
				if err := t.post(ctx, db, project, l.Who, "runlog-"+l.ID, text); err != nil {
					return err
				}
				if err := t.c.Lines.Told(l); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	t.failed(what, errors.Join(errs...))
}

// post puts one note of skein's own into agent's inbox. Its id is no
// message's, so it never counts as a note that wakes an agent
// (facts/inbox, FromSender).
func (t *teller) post(ctx context.Context, db FleetDatabase, project, agent, id, text string) error {
	held, _ := db.(spec.InboxRows) //nolint:errcheck // a database with no inbox: the inbox refuses the note, by name
	return t.c.Inbox(held).Post(ctx, t.c.State, project, agent, spec.InboxNote{ID: id, At: t.now().UTC(), From: "skein", Text: clipped(text)})
}

// clipped is text cut to what the inbox holds of one note.
func clipped(text string) string {
	if len(text) <= spec.InboxMaxText {
		return text
	}
	return strings.ToValidUTF8(text[:spec.InboxMaxText], "")
}

// with has do read project's database and the agents whose session runs. It
// is held open meanwhile and never opened for this: with none open, no
// session of the fleet has called lately, and what is to be told waits.
func (t *teller) with(ctx context.Context, project string, do func(db FleetDatabase, live map[string]bool) error) error {
	t.f.copying.RLock()
	defer t.f.copying.RUnlock()
	db := t.f.databases()[project]
	if db == nil {
		return nil
	}
	rows, ok := db.(needRows)
	if !ok {
		return fmt.Errorf("%s's database does not say who runs", project)
	}
	live, err := t.live(ctx, rows, project)
	if err != nil {
		return err
	}
	return do(db, live)
}

// live is project's agents whose bound process runs and whose row does not
// say they were parked or stopped since. A process not read is not live.
func (t *teller) live(ctx context.Context, rows needRows, project string) (map[string]bool, error) {
	bound, err := t.f.memory(project).Bindings(ctx, rows, project)
	if err != nil {
		return nil, fmt.Errorf("%s's sessions: %w", project, err)
	}
	agents, err := t.f.memory(project).AgentStates(ctx, rows, project)
	if err != nil {
		return nil, fmt.Errorf("%s's agents: %w", project, err)
	}
	out := map[string]bool{}
	for _, b := range bound {
		ended := slices.ContainsFunc(agents, func(a spec.AgentState) bool {
			return a.Agent == b.Agent && a.Machine == t.f.host && a.State != spec.AgentRunning && !a.Since.Before(b.At)
		})
		if !ended && b.PID != nil && *b.PID > 0 && t.c.Alive(*b.PID, b.PIDStart) == spec.Yes {
			out[b.Agent] = true
		}
	}
	return out, nil
}
