package cmd

// A turn's start moves nothing a round acts on, so none runs for it
// (plan.Reads), and the reading the Engine keeps would call the agent idle
// until the next. The worker words its own last reading again instead, with
// that agent working: no agent is read and no round runs.

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/readings"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// begunTurns are the turns begun since a worker's rounds last read their
// agents, and its last whole reading, which each is put on.
type begunTurns struct {
	put func(context.Context, spec.EngineReadingPut)
	// told holds one word that a turn began; those before it is taken are one.
	told chan struct{}

	// putting is held through a put, so an older reading never lands after a
	// newer one; mu is never held while the Engine is asked, so the stream's
	// goroutine does not wait on it.
	putting sync.Mutex
	mu      sync.Mutex
	last    spec.EngineReadingPut // as the round read it, no turn put on it
	began   map[string]time.Time

	// rows sends what a screen shows of the agents (agentshown.go), nil for
	// none; it is held under putting. open are the turns begun since a round
	// last read their agents, whether or not it read a whole world, which
	// began waits for; said is what was told of the rows' failures. saved is
	// whether each agent's unsaved work was read since its last turn's end,
	// with none for an agent not seen at rest yet (workDue). down is how
	// often the folder of each agent that is down was read since it went
	// down (downDue), and anew is how many folders this round read or left to
	// be read beside it. waiting are those left, in turn, late the agents
	// whose work is still to be sent from them (Folders), and unsent the rows
	// that go with it; due holds one word that some wait, and refused is why
	// the Engine did not take the last of them.
	rows  *agentrows.Shown
	open  map[string]time.Time
	saved map[string]bool
	down  map[string]int
	anew  int
	said  ui.Told

	waiting []workFolder
	late    map[string]bool
	unsent  []spec.AgentShown
	due     chan struct{}
	refused error
}

// newBegunTurns are project's, with no reading yet. They outlive the crew
// that opened with them (reread), so they hold none.
func newBegunTurns(state, project string) *begunTurns {
	b := &begunTurns{told: make(chan struct{}, 1), began: map[string]time.Time{}, open: map[string]time.Time{}, saved: map[string]bool{}, down: map[string]int{}, late: map[string]bool{}, due: make(chan struct{}, 1),
		put: func(ctx context.Context, m spec.EngineReadingPut) { putReading(ctx, state, project, m) }}
	if EngineShown != nil {
		b.rows = &agentrows.Shown{Rows: EngineShown(state), Project: project}
	}
	return b
}

// heard takes a turn's start, and drops one whose turn or session has ended:
// the round that end wakes reads the agent. It asks nobody.
func (b *begunTurns) heard(m spec.Moved, at time.Time) {
	if m.Table != spec.MovedEvents || m.Agent == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch m.What {
	case spec.SpoolTurnStart:
		b.began[m.Agent] = at
		if b.rows != nil {
			b.open[m.Agent] = at
			delete(b.down, m.Agent)
		}
		select {
		case b.told <- struct{}{}:
		default:
		}
	case spec.SpoolTurnEnd, spec.SpoolTurnError, spec.SpoolSessionEnd:
		delete(b.began, m.Agent)
		delete(b.open, m.Agent)
		if b.rows != nil {
			b.saved[m.Agent] = false
		}
	}
}

// workAnew is how many agents' folders one round reads at most, each about
// seven git programs; the rest are the next rounds'.
const workAnew = 8

// workDue is whether agent's unsaved work is to be read now, by a round that
// read it in state, and takes it as read: once after each turn's end, and
// once for one this worker first sees at rest. A turn that ends while its
// folder is read makes it due again.
func (b *begunTurns) workDue(agent, state string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	saved, seen := b.saved[agent]
	if saved || !seen && state == string(contract.Working) || state == string(contract.NotStarted) || b.anew >= workAnew {
		return false
	}
	b.anew++
	b.saved[agent] = true
	return true
}

// downReads is how often the folder of an agent that is down is read before
// it stands as unread, where git can't read it.
const downReads = 3

// downDue is whether the folder of agent, which is down, is still to be read
// since it went down, as a crash in mid turn sends no turn's end; and whether
// it is to be read now, which counts as one of its reads (downRead). Its next
// turn makes it due again. A folder due and not read now has a later round's
// turn.
func (b *begunTurns) downDue(agent string) (due, now bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.down[agent] >= downReads && b.saved[agent] {
		return false, false
	}
	if b.anew >= workAnew {
		return true, false
	}
	b.anew++
	b.down[agent]++
	b.saved[agent] = true
	delete(b.late, agent) // the round reads it now, so what was read before is not sent over that
	return true, true
}

// downRead takes the folder of agent as read whole, so it is not read again
// while agent is down. A turn begun meanwhile leaves it due.
func (b *begunTurns) downRead(agent string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.down[agent]; ok {
		b.down[agent] = downReads
	}
}

// workOf is the unsaved work last read of each agent: read, what this round
// just read, which the round's rows take with them, over what the Engine holds.
func (b *begunTurns) workOf(ctx context.Context, read map[string]*spec.ShownWork) map[string]*spec.ShownWork {
	b.putting.Lock()
	defer b.putting.Unlock()
	b.rows.Owe(read)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
	defer cancel()
	return b.rows.Work(ctx)
}

// Folders reads the folders the rounds leave, one after another, and sends
// what each holds unsaved, until ctx ends. It is run as the worker's triggers
// are, so it ends with the worker, and wakes no round: what it had not read
// then is due again with the next worker, and the rows that waited on it go.
func (b *begunTurns) Folders(ctx context.Context, _ chan<- plan.Event) {
	for {
		select {
		case <-ctx.Done():
			b.readWaiting(ctx)
			return
		case <-b.due:
			b.readWaiting(ctx)
		}
	}
}

// readWaiting reads the folders waiting and sends their work and the rows that
// wait on it, in one message. The work of an agent that went down meanwhile is
// the round's that read it since (downDue), and one the roster dropped is
// nobody's. Why the Engine did not take them, a later round says.
func (b *begunTurns) readWaiting(ctx context.Context) {
	b.mu.Lock()
	folders := b.waiting
	b.waiting = nil
	b.mu.Unlock()
	read := make(map[string]*spec.ShownWork, len(folders))
	for _, f := range folders {
		w := f.work(ctx)
		if ctx.Err() != nil {
			break // git was stopped, which says nothing of the folder
		}
		read[f.agent] = w
	}
	b.putting.Lock()
	defer b.putting.Unlock()
	b.mu.Lock()
	maps.DeleteFunc(read, func(a string, _ *spec.ShownWork) bool { return !b.late[a] })
	for _, f := range folders {
		if !slices.ContainsFunc(b.waiting, func(w workFolder) bool { return w.agent == f.agent }) {
			delete(b.late, f.agent)
		}
	}
	told := b.withUnsent(nil)
	b.unsent = nil
	b.mu.Unlock()
	if len(read)+len(told) == 0 {
		return
	}
	b.rows.Owe(read)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
	defer cancel()
	err := b.rows.Send(ctx, time.Now(), told)
	b.mu.Lock()
	b.refused = err
	b.mu.Unlock()
}

// withUnsent is told and, of each agent told does not name, the row an earlier
// round left unsent, shown working where a turn began since; b.mu is held.
func (b *begunTurns) withUnsent(told []spec.AgentShown) []spec.AgentShown {
	for _, t := range b.unsent {
		if slices.ContainsFunc(told, func(n spec.AgentShown) bool { return n.Agent == t.Agent }) {
			continue
		}
		if at, ok := b.open[t.Agent]; ok {
			t, _ = agentrows.Working(t, at)
		}
		told = append(told, t)
	}
	return told
}

// Trigger puts the last reading again for each turn begun, until ctx ends.
// It is run as the worker's triggers are and wakes no round.
func (b *begunTurns) Trigger(ctx context.Context, _ chan<- plan.Event) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.told:
			b.again(ctx)
		}
	}
}

// again puts the last reading with the turns begun since, where there is one.
func (b *begunTurns) again(ctx context.Context) {
	b.putting.Lock()
	defer b.putting.Unlock()
	b.mu.Lock()
	m, changed := b.marked()
	open := maps.Clone(b.open)
	b.mu.Unlock()
	if changed {
		b.put(ctx, m)
	}
	if b.rows != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
		defer cancel()
		_ = b.rows.Begun(ctx, time.Now(), open) //nolint:errcheck // what the Engine did not take, the agent's next round sends
	}
}

// keep drops the row of each agent roster does not name (agentrows), and
// forgets that its unsaved work was read, so one that comes back has it read
// again.
func (b *begunTurns) keep(ctx context.Context, roster []string) error {
	b.putting.Lock()
	defer b.putting.Unlock()
	if len(roster) > 0 {
		b.mu.Lock()
		maps.DeleteFunc(b.saved, func(a string, _ bool) bool { return !slices.Contains(roster, a) })
		maps.DeleteFunc(b.down, func(a string, _ int) bool { return !slices.Contains(roster, a) })
		maps.DeleteFunc(b.late, func(a string, _ bool) bool { return !slices.Contains(roster, a) })
		b.unsent = slices.DeleteFunc(b.unsent, func(s spec.AgentShown) bool { return !slices.Contains(roster, s.Agent) })
		b.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
	defer cancel()
	return b.rows.Keep(ctx, roster)
}

// show sends told, what a round begun at from read of its agents, and ends
// that round's count of folders. A turn begun after from may be in none of
// told, so its agent is shown working. Where the round leaves folders to be
// read, told goes with their work in one message, once git has answered
// (Folders), and the round waits on neither: what is returned then is why the
// Engine did not take the last that went so.
func (b *begunTurns) show(ctx context.Context, told []spec.AgentShown, folders []workFolder, from time.Time) error {
	b.putting.Lock()
	defer b.putting.Unlock()
	b.mu.Lock()
	b.anew = 0
	for i, t := range told {
		at, ok := b.open[t.Agent]
		switch {
		case !ok:
		case at.Before(from):
			delete(b.open, t.Agent)
		default:
			told[i], _ = agentrows.Working(t, at)
		}
	}
	told, b.unsent = b.withUnsent(told), nil
	if len(folders) > 0 {
		defer b.mu.Unlock()
		b.unsent, b.waiting = told, append(b.waiting, folders...)
		for _, f := range folders {
			b.late[f.agent] = true
		}
		select {
		case b.due <- struct{}{}:
		default:
		}
		return b.refused
	}
	b.refused = nil
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
	defer cancel()
	return b.rows.Send(ctx, time.Now(), told)
}

// whole puts m, a round's reading begun at from, which read the agents read
// says. A turn begun after from may be in none of what it read, and an agent
// it did not read is as an older round had it, so those turns stay.
func (b *begunTurns) whole(ctx context.Context, m spec.EngineReadingPut, from time.Time, read func(agent string) bool) {
	b.putting.Lock()
	defer b.putting.Unlock()
	if m.Report != nil { // else it did not encode, and leaves the last as it was
		b.mu.Lock()
		b.last = m
		for agent, at := range b.began {
			if read(agent) && at.Before(from) {
				delete(b.began, agent)
			}
		}
		m, _ = b.marked()
		b.mu.Unlock()
	}
	b.put(ctx, m)
}

// marked is the last reading with each agent whose turn began working, and
// whether that changed it; b.mu is held.
func (b *begunTurns) marked() (_ spec.EngineReadingPut, changed bool) {
	m := b.last
	if m.Report == nil || len(b.began) == 0 {
		return m, false
	}
	var r StatusReport
	if err := json.Unmarshal(m.Report, &r); err != nil {
		return m, false
	}
	for i := range r.Agents {
		a := &r.Agents[i]
		if _, ok := b.began[a.Name]; !ok || a.State == string(contract.Working) {
			continue
		}
		if a.State == string(contract.WaitingOnYou) {
			a.Note = "" // what it waited for
		}
		a.State, a.Source, a.Why, a.Needs = string(contract.Working), contract.SourceHook, "", ""
		changed = true
	}
	if !changed {
		return m, false
	}
	m, err := readings.Again(m, r)
	return m, err == nil
}
