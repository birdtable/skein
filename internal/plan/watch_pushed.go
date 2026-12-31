package plan

// The watch's trigger on what the Engine is told: the Engine's
// stream of commits, followed for one fleet, in place of a poll of its
// ledger. A round starts on a ledger line whose action the plan reads, on a
// session's event that moves what the plan reads of the agent, on a read that
// found the fleet's reading stale, and when the Engine says to read the whole
// fleet again. A tool call, a guard's answer,
// a sample and the round's own rows start none: an agent at work wrote a
// line or an event for each, and each ran a round.
//
// Room is the machine's: while a fleet holds a start queued on the machine
// cap, memory or the disk, an end in any other fleet on the machine starts
// its round too, so the queue does not wait for its safety round.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Follow is the Engine's stream of commits after a cursor, as
// spec.EngineStream has it.
type Follow func(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error)

// quietLines are the ledger actions no reader of the plan reads, so a line
// of one starts no round: the watch's own line, a guard's answer to a hook
// (passed over by every fold in facts/ledger's index), a job's slot let go
// (it names no agent, and the jobs that wait watch the slots), a round's own
// audit, and the Engine's keeping of the database. Every other action starts one, the Engine's gap
// among them: facts/ledger's folds read each
// line of an agent, whatever its action, for ClosedSince and LastRan, so an
// action the plan seems not to read is read there.
var quietLines = map[string]bool{ //nolint:gochecknoglobals // a fixed list, read only
	spec.LedgerWatch:        true,
	spec.LedgerDecision:     true,
	spec.LedgerSwept:        true,
	spec.LedgerCompacted:    true,
	spec.LedgerRested:       true,
	spec.LedgerJobTaken:     true,
	spec.LedgerMissed:       true,
	spec.LedgerWriteGranted: true,
}

// sessionEvents are the event kinds that move what a round reads of an
// agent: its session began or ended, its turn ended, by itself or in an
// error, or it waits on a person. A turn's start, a tool call, a guard's
// answer, a sample and the rest move nothing a round acts on.
var sessionEvents = map[string]bool{ //nolint:gochecknoglobals // a fixed list, read only
	spec.SpoolSessionStart: true,
	spec.SpoolSessionEnd:   true,
	spec.SpoolTurnEnd:      true,
	spec.SpoolTurnError:    true,
	spec.SpoolAttention:    true,
}

// Reads is why a round should run for m, a move of the fleet's on the
// Engine's stream, and false when nothing the plan reads moved: a ledger
// line of a quiet action, an event of a kind no round acts on, or a row the
// rounds write themselves (agent_state, holds, the queue and the rest, each
// sent after a round and each a round's own result). A Table of "" is the
// Engine's word to read the whole fleet again, and always runs one.
func Reads(m spec.Moved) (string, bool) {
	switch m.Table {
	case "":
		return "the Engine: read the whole fleet again", true
	case spec.MovedReading:
		return "a read found the reading stale", true
	case spec.MovedLedger:
		if quietLines[m.What] {
			return "", false
		}
		return "changed: " + agentOr(m.Agent) + " " + m.What, true
	case spec.MovedEvents:
		if !sessionEvents[m.What] {
			return "", false
		}
		return "changed: the session of " + agentOr(m.Agent) + ", " + m.What, true
	}
	return "", false
}

// MovedAfter is why a round should run for what a fleet's ledger and its
// events, lines and events, hold from after at: the first of either that
// Reads takes, "" for none.
func MovedAfter(at time.Time, lines []spec.LedgerLine, events []spec.SpoolEvent) string {
	for _, l := range lines {
		if why, ok := Reads(spec.Moved{Table: spec.MovedLedger, Agent: l.Agent, What: l.Action}); ok && l.At.After(at) {
			return why
		}
	}
	for _, e := range events {
		if why, ok := Reads(spec.Moved{Table: spec.MovedEvents, Agent: e.Agent, What: e.Kind}); ok && e.TS.After(at) {
			return why
		}
	}
	return ""
}

// Frees is why a fleet with a start queued on the machine's room should run
// a round for m, a move of another fleet's, and false when m frees nothing
// of the machine's: a session closed or parked through its launcher, its
// place on the machine let go, or a session that ended, its memory let go.
func Frees(m spec.Moved) (string, bool) {
	switch {
	case m.Table == spec.MovedLedger && (m.What == spec.LedgerClosed || m.What == spec.LedgerParked),
		m.Table == spec.MovedEvents && m.What == spec.SpoolSessionEnd:
		return "room freed: " + m.Project + "'s " + agentOr(m.Agent) + " " + m.What, true
	}
	return "", false
}

// agentOr is agent, or "the fleet" for a line or event of the fleet's own.
func agentOr(agent string) string {
	if agent == "" {
		return "the fleet"
	}
	return agent
}

// Pushed is the watch's trigger on the Engine's stream: it follows project's
// commits and fires on each that Reads takes, naming its agent and what
// moved. The stream is followed from the moment Pushed is called, before
// the first round, so a line that lands while the first round reads is not
// lost. A stream that can't be followed, or that ends, as when the Engine
// restarts, fires a round, since what moved meanwhile is not known, and is
// followed again after retry from where it stood: the Engine hands what it
// kept since, or a word to read the whole fleet again. While waiting says
// the fleet holds a start queued on the machine's room (Plan.OnMachineRoom),
// another fleet's move that Frees takes fires too; nil is never. heard, when
// set, is told every event of project's agents as it comes, a tool call's
// among them, which starts no round, each close and park of one, and the
// Engine's word that some were lost, a Table of "" with no agent.
func Pushed(ctx context.Context, follow Follow, project string, retry time.Duration, waiting func() bool, heard func(spec.Moved)) Trigger {
	moved, err := follow(ctx, spec.StreamCursor{})
	return func(ctx context.Context, ch chan<- Event) {
		var at spec.StreamCursor
		for {
			if err != nil {
				send(ctx, ch, Event{Why: "the Engine's stream could not be followed: " + err.Error()})
			} else if !relay(ctx, moved, told{project, waiting, heard}, &at, ch) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry):
			}
			moved, err = follow(ctx, at)
		}
	}
}

// told is whose moves relay tells of, as Pushed takes them.
type told struct {
	project string
	waiting func() bool
	heard   func(spec.Moved)
}

// relay sends on ch the event of each of to's project's moves on moved that Reads
// takes, and of each other fleet's that Frees takes while waiting, keeping
// in at the cursor of the last move seen, until moved ends, which it sends
// too. false when ctx ends first.
func relay(ctx context.Context, moved <-chan spec.Moved, to told, at *spec.StreamCursor, ch chan<- Event) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case m, ok := <-moved:
			if !ok {
				send(ctx, ch, Event{Why: "the Engine's stream ended"})
				return true
			}
			*at = m.Cursor
			if to.heard != nil && m.Project == to.project && tells(m) {
				to.heard(m)
			}
			if e, ok := wakes(m, to.project, to.waiting); ok {
				send(ctx, ch, e)
			}
		}
	}
}

// tells is whether m says what an agent does, or that moves were lost.
func tells(m spec.Moved) bool {
	switch m.Table {
	case "":
		return true
	case spec.MovedEvents:
		return m.Agent != ""
	case spec.MovedLedger:
		return m.Agent != "" && (m.What == spec.LedgerClosed || m.What == spec.LedgerParked)
	}
	return false
}

// wakes is the event a round of project's runs for at m: a move of its own
// that Reads takes, its agent's, or another fleet's that Frees takes while
// waiting, which is no agent's of project.
func wakes(m spec.Moved, project string, waiting func() bool) (Event, bool) {
	if m.Project == project {
		why, ok := Reads(m)
		return Event{Agent: m.Agent, What: m.What, Why: why}, ok
	}
	if waiting == nil || !waiting() {
		return Event{}, false
	}
	why, ok := Frees(m)
	return Event{What: m.What, Why: why}, ok
}
