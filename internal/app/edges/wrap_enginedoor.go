package edges

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineDoorLink is how the edges' table lists skein-engine's socket, as
// a person's up, start and stop ask it.
func EngineDoorLink() Link {
	return Link{
		Adapter:   "engineclient",
		Direction: "out, local socket",
		Protocol:  "HTTP over skein-engine's Unix socket in skein's state folder",
		R9:        "open: an engine that does not answer is said, and the command runs its own round",
	}
}

// WrapEngineDoor returns a spec.EngineDoor that calls d through r, one
// edge event per request, its target the fleet where the request names
// one, and l, its row, registered in Linked; it is an error only where
// Register refuses l. It holds no state of its own and changes no argument
// and no result (7.7 rule 10).
func WrapEngineDoor(d spec.EngineDoor, r *Recorder, l Link) (spec.EngineDoor, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineDoorEdge{d: d, r: r, adapter: l.Adapter}, nil
}

type engineDoorEdge struct {
	d       spec.EngineDoor
	r       *Recorder
	adapter string
}

// Up is spec.EngineDoor's Up, recorded.
func (w engineDoorEdge) Up(ctx context.Context) error {
	return w.r.CallContext(ctx, w.adapter, "up", "", func() (Sent, error) {
		return Sent{}, w.d.Up(ctx)
	})
}

// Fleets is spec.EngineDoor's Fleets, recorded.
func (w engineDoorEdge) Fleets(ctx context.Context) (spec.EngineFleets, error) {
	return fleetsCall(ctx, w.r, w.adapter, w.d.Fleets)
}

// fleetsCall is the read of the engine's fleets, recorded, for each port
// that asks it.
func fleetsCall(ctx context.Context, r *Recorder, adapter string, read func(context.Context) (spec.EngineFleets, error)) (spec.EngineFleets, error) {
	var out spec.EngineFleets
	err := r.CallContext(ctx, adapter, "fleets", "", func() (Sent, error) {
		var err error
		out, err = read(ctx)
		return Sent{}, err
	})
	return out, err
}

// Await is spec.EngineDoor's Await, recorded.
func (w engineDoorEdge) Await(ctx context.Context, by time.Time) error {
	return w.r.CallContext(ctx, w.adapter, "await", "", func() (Sent, error) {
		return Sent{}, w.d.Await(ctx, by)
	})
}

// Own is spec.EngineDoor's Own, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w engineDoorEdge) Own(ctx context.Context, f spec.Fleet) (spec.EngineFleets, error) {
	var out spec.EngineFleets
	err := w.r.CallContext(ctx, w.adapter, "own", f.Name, func() (Sent, error) {
		var err error
		out, err = w.d.Own(ctx, f)
		return Sent{}, err
	})
	return out, err
}

// LetGo is spec.EngineDoor's LetGo, recorded.
func (w engineDoorEdge) LetGo(ctx context.Context, name string) (spec.EngineFleets, error) {
	var out spec.EngineFleets
	err := w.r.CallContext(ctx, w.adapter, "let-go", name, func() (Sent, error) {
		var err error
		out, err = w.d.LetGo(ctx, name)
		return Sent{}, err
	})
	return out, err
}

// Apply is spec.EngineDoor's Apply, recorded, its target the fleet.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w engineDoorEdge) Apply(ctx context.Context, c spec.EngineCommand) (spec.EngineQueued, error) {
	var out spec.EngineQueued
	err := w.r.CallContext(ctx, w.adapter, "apply", c.Fleet, func() (Sent, error) {
		var err error
		out, err = w.d.Apply(ctx, c)
		return Sent{}, err
	})
	return out, err
}

// Applied is spec.EngineDoor's Applied, recorded.
func (w engineDoorEdge) Applied(ctx context.Context, id string, wait time.Duration) (spec.EngineApplied, bool, error) {
	var (
		out  spec.EngineApplied
		done bool
	)
	err := w.r.CallContext(ctx, w.adapter, "applied", "", func() (Sent, error) {
		var err error
		out, done, err = w.d.Applied(ctx, id, wait)
		return Sent{}, err
	})
	return out, done, err
}

// WrapEngineCommands returns a spec.EngineCommands that calls c through r,
// one edge event per request, its target the fleet, and l, the engine
// door's row, registered in Linked; it is an error only where Register
// refuses l. It holds no state of its own and changes no argument and no
// result (7.7 rule 10).
func WrapEngineCommands(c spec.EngineCommands, r *Recorder, l Link) (spec.EngineCommands, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineCommandsEdge{c: c, r: r, adapter: l.Adapter}, nil
}

type engineCommandsEdge struct {
	c       spec.EngineCommands
	r       *Recorder
	adapter string
}

// Pending is spec.EngineCommands' Pending, recorded.
func (w engineCommandsEdge) Pending(ctx context.Context, fleet string, kept bool, wait time.Duration) (spec.EngineCommand, bool, error) {
	var (
		out spec.EngineCommand
		ok  bool
	)
	err := w.r.CallContext(ctx, w.adapter, "pending", fleet, func() (Sent, error) {
		var err error
		out, ok, err = w.c.Pending(ctx, fleet, kept, wait)
		return Sent{}, err
	})
	return out, ok, err
}

// Landed is spec.EngineCommands' Landed, recorded.
func (w engineCommandsEdge) Landed(ctx context.Context, id string, so []spec.EngineAction) error {
	return w.r.CallContext(ctx, w.adapter, "landed", "", func() (Sent, error) {
		return Sent{}, w.c.Landed(ctx, id, so)
	})
}

// Done is spec.EngineCommands' Done, recorded.
func (w engineCommandsEdge) Done(ctx context.Context, a spec.EngineApplied) error {
	return w.r.CallContext(ctx, w.adapter, "done", "", func() (Sent, error) {
		return Sent{}, w.c.Done(ctx, a)
	})
}

// WrapEngineRows returns a spec.EngineRows that calls rows through r, one
// edge event per request, its target the fleet the row names, and l, the
// engine door's row, registered in Linked; it is an error only where
// Register refuses l. It holds no state of its own and changes no argument
// and no result (7.7 rule 10).
func WrapEngineRows(rows spec.EngineRows, r *Recorder, l Link) (spec.EngineRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	w := engineRowsEdge{rows: rows, r: r, adapter: l.Adapter}
	if round, ok := rows.(spec.RoundRows); ok {
		return roundRowsEdge{engineRowsEdge: w, round: round}, nil
	}
	return w, nil
}

// roundRowsEdge is engineRowsEdge over rows that take a round in one message.
type roundRowsEdge struct {
	engineRowsEdge
	round spec.RoundRows
}

// PutAgentRound is spec.RoundRows' PutAgentRound, recorded.
func (w roundRowsEdge) PutAgentRound(ctx context.Context, a spec.AgentRound) error {
	return w.r.CallContext(ctx, w.adapter, "agent-round", a.Project, func() (Sent, error) {
		return Sent{}, w.round.PutAgentRound(ctx, a)
	})
}

type engineRowsEdge struct {
	rows    spec.EngineRows
	r       *Recorder
	adapter string
}

// PutOrchestrator is spec.EngineRows' PutOrchestrator, recorded.
func (w engineRowsEdge) PutOrchestrator(ctx context.Context, o spec.Orchestrator) error {
	return w.r.CallContext(ctx, w.adapter, "orchestrator", o.Project, func() (Sent, error) {
		return Sent{}, w.rows.PutOrchestrator(ctx, o)
	})
}

// PutAgentState is spec.EngineRows' PutAgentState, recorded.
func (w engineRowsEdge) PutAgentState(ctx context.Context, a spec.AgentState) error {
	return w.r.CallContext(ctx, w.adapter, "agent-state", a.Project, func() (Sent, error) {
		return Sent{}, w.rows.PutAgentState(ctx, a)
	})
}

// SeeAgent is spec.EngineRows' SeeAgent, recorded.
func (w engineRowsEdge) SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error {
	return w.r.CallContext(ctx, w.adapter, "seen", project, func() (Sent, error) {
		return Sent{}, w.rows.SeeAgent(ctx, project, machine, agent, at)
	})
}

// PutQueued is spec.EngineRows' PutQueued, recorded.
func (w engineRowsEdge) PutQueued(ctx context.Context, q spec.Queued) error {
	return w.r.CallContext(ctx, w.adapter, "queue", q.Project, func() (Sent, error) {
		return Sent{}, w.rows.PutQueued(ctx, q)
	})
}

// Queued is spec.EngineRows' Queued, recorded.
func (w engineRowsEdge) Queued(ctx context.Context, project string) (out []spec.Queued, err error) {
	err = w.r.CallContext(ctx, w.adapter, "queue-open", project, func() (Sent, error) {
		out, err = w.rows.Queued(ctx, project)
		return Sent{}, err
	})
	return out, err
}

// PutTimer is spec.EngineRows' PutTimer, recorded.
func (w engineRowsEdge) PutTimer(ctx context.Context, t spec.Timer) error {
	return w.r.CallContext(ctx, w.adapter, "timer", t.Project, func() (Sent, error) {
		return Sent{}, w.rows.PutTimer(ctx, t)
	})
}

// WrapEngineReads returns a spec.EngineReads that calls reads through r,
// one edge event per request, its target the fleet it reads, and l, the
// engine door's row, registered in Linked; it is an error only where
// Register refuses l. It holds no state of its own and changes no argument
// and no result (7.7 rule 10).
func WrapEngineReads(reads spec.EngineReads, r *Recorder, l Link) (spec.EngineReads, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineReadsEdge{reads: reads, r: r, adapter: l.Adapter}, nil
}

type engineReadsEdge struct {
	reads   spec.EngineReads
	r       *Recorder
	adapter string
}

// AgentStates is spec.EngineReads' AgentStates, recorded.
func (w engineReadsEdge) AgentStates(ctx context.Context, project string) ([]spec.AgentState, error) {
	return recordedRead(ctx, w, "agents", project, func() ([]spec.AgentState, error) { return w.reads.AgentStates(ctx, project) })
}

// EventsOfKind is spec.EngineReads' EventsOfKind, recorded.
func (w engineReadsEdge) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	return recordedRead(ctx, w, "events", project, func() ([]spec.SpoolEvent, error) {
		return w.reads.EventsOfKind(ctx, project, kind, from, to)
	})
}

// EventsEach is spec.EngineEventPages' EventsEach, recorded as one read, where
// the reads it wraps take one: an error where they do not, so the caller reads
// the rows whole.
func (w engineReadsEdge) EventsEach(ctx context.Context, project, kind string, from, to time.Time, each func(page []spec.SpoolEvent) error) error {
	pages, ok := w.reads.(spec.EngineEventPages)
	if !ok {
		return errors.New("these engine reads take no pages")
	}
	_, err := recordedRead(ctx, w, "events", project, func() (struct{}, error) {
		return struct{}{}, pages.EventsEach(ctx, project, kind, from, to, each)
	})
	return err
}

// EventsAfter is spec.EngineEventIncrements' EventsAfter, recorded, where
// the reads it wraps take one: an error where they do not, so the caller
// reads every row again.
func (w engineReadsEdge) EventsAfter(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (rows []spec.SpoolEvent, held int, counted bool, err error) {
	inc, ok := w.reads.(spec.EngineEventIncrements)
	if !ok {
		return nil, 0, false, errors.New("these engine reads take no cursor")
	}
	type got struct {
		rows    []spec.SpoolEvent
		held    int
		counted bool
	}
	g, err := recordedRead(ctx, w, "events", project, func() (got, error) {
		rows, held, counted, err := inc.EventsAfter(ctx, project, kind, from, to, after)
		return got{rows, held, counted}, err
	})
	rows, held, counted = g.rows, g.held, g.counted
	return rows, held, counted, err
}

// WrapEngineLedger returns a spec.EngineLedger that calls ledger through r,
// one edge event per read, its target the fleet read, and l, the engine
// door's row, registered in Linked; it is an error only where Register
// refuses l. It holds no state of its own and changes no argument and no
// result (7.7 rule 10).
func WrapEngineLedger(ledger spec.EngineLedger, r *Recorder, l Link) (spec.EngineLedger, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineLedgerEdge{ledger: ledger, r: r, adapter: l.Adapter}, nil
}

type engineLedgerEdge struct {
	ledger  spec.EngineLedger
	r       *Recorder
	adapter string
}

// Ledger is spec.EngineLedger's Ledger, recorded.
func (w engineLedgerEdge) Ledger(ctx context.Context, project, machine string, out io.Writer) error {
	return w.r.CallContext(ctx, w.adapter, "ledger", project, func() (Sent, error) {
		return Sent{}, w.ledger.Ledger(ctx, project, machine, out)
	})
}

// LedgerAfter is spec.EngineLedger's LedgerAfter, recorded.
func (w engineLedgerEdge) LedgerAfter(ctx context.Context, project, machine string, after uint64, out io.Writer) error {
	return w.r.CallContext(ctx, w.adapter, "ledger", project, func() (Sent, error) {
		return Sent{}, w.ledger.LedgerAfter(ctx, project, machine, after, out)
	})
}

// LedgerPicked is spec.EnginePicker's, recorded; a ledger that picks
// nothing is asked for its whole chain, which its reader picks from.
func (w engineLedgerEdge) LedgerPicked(ctx context.Context, project, machine string, pick spec.LedgerPick, out io.Writer) error {
	return w.r.CallContext(ctx, w.adapter, "ledger", project, func() (Sent, error) {
		return Sent{}, picked(ctx, w.ledger, project, machine, pick, out)
	})
}

func picked(ctx context.Context, l spec.EngineLedger, project, machine string, pick spec.LedgerPick, out io.Writer) error {
	if p, ok := l.(spec.EnginePicker); ok {
		return p.LedgerPicked(ctx, project, machine, pick, out)
	}
	return l.Ledger(ctx, project, machine, out)
}

// WrapEngineLedgerPolled is WrapEngineLedger for a reader that asks over and
// over, as a watch does: an edge event for each read that fails and none for
// one that answers, which would otherwise be most of the spool.
func WrapEngineLedgerPolled(ledger spec.EngineLedger, r *Recorder, l Link) (spec.EngineLedger, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return polledLedgerEdge{ledger: ledger, r: r, adapter: l.Adapter}, nil
}

type polledLedgerEdge struct {
	ledger  spec.EngineLedger
	r       *Recorder
	adapter string
}

// Ledger is spec.EngineLedger's Ledger, recorded where it fails.
func (w polledLedgerEdge) Ledger(ctx context.Context, project, machine string, out io.Writer) error {
	return w.read(project, func() error { return w.ledger.Ledger(ctx, project, machine, out) })
}

// LedgerAfter is spec.EngineLedger's LedgerAfter, recorded where it fails.
func (w polledLedgerEdge) LedgerAfter(ctx context.Context, project, machine string, after uint64, out io.Writer) error {
	return w.read(project, func() error { return w.ledger.LedgerAfter(ctx, project, machine, after, out) })
}

// LedgerPicked is spec.EnginePicker's, recorded where it fails.
func (w polledLedgerEdge) LedgerPicked(ctx context.Context, project, machine string, pick spec.LedgerPick, out io.Writer) error {
	return w.read(project, func() error { return picked(ctx, w.ledger, project, machine, pick, out) })
}

func (w polledLedgerEdge) read(project string, call func() error) error {
	e, err := w.r.run(w.adapter, "ledger", project, func() (Sent, error) { return Sent{}, call() })
	if err != nil {
		w.r.record(e)
	}
	return err
}

// WrapLedgerRecorder returns a spec.LedgerRecorder that sends each line to
// rec through r, one edge event per line, its target the fleet, and l, the
// engine door's row, registered in Linked; it is an error only where
// Register refuses l. It holds no state of its own and changes no argument
// and no result (7.7 rule 10).
func WrapLedgerRecorder(rec spec.LedgerRecorder, r *Recorder, l Link) (spec.LedgerRecorder, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return ledgerRecorderEdge{rec: rec, r: r, adapter: l.Adapter}, nil
}

type ledgerRecorderEdge struct {
	rec     spec.LedgerRecorder
	r       *Recorder
	adapter string
}

// RecordLine is spec.LedgerRecorder's RecordLine, recorded.
func (w ledgerRecorderEdge) RecordLine(ctx context.Context, project string, line []byte) error {
	return w.r.CallContext(ctx, w.adapter, "ledger.record", project, func() (Sent, error) {
		return Sent{}, w.rec.RecordLine(ctx, project, line)
	})
}

// WrapEngineAnchors returns a spec.EngineAnchors that calls anchors through
// r, one edge event per request, its target the fleet, and l, the engine
// door's row, registered in Linked; it is an error only where Register
// refuses l. It holds no state of its own and changes no argument and no
// result (7.7 rule 10).
func WrapEngineAnchors(anchors spec.EngineAnchors, r *Recorder, l Link) (spec.EngineAnchors, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineAnchorsEdge{anchors: anchors, r: r, adapter: l.Adapter}, nil
}

type engineAnchorsEdge struct {
	anchors spec.EngineAnchors
	r       *Recorder
	adapter string
}

// AnchorState is spec.EngineAnchors' AnchorState, recorded.
func (w engineAnchorsEdge) AnchorState(ctx context.Context, project, machine string) (spec.AnchorState, error) {
	var out spec.AnchorState
	err := w.r.CallContext(ctx, w.adapter, "anchor-state", project, func() (Sent, error) {
		var err error
		out, err = w.anchors.AnchorState(ctx, project, machine)
		return Sent{}, err
	})
	return out, err
}

// PutAnchor is spec.EngineAnchors' PutAnchor, recorded.
func (w engineAnchorsEdge) PutAnchor(ctx context.Context, project string, row spec.AnchorRow) error {
	return w.r.CallContext(ctx, w.adapter, "anchor", project, func() (Sent, error) {
		return Sent{}, w.anchors.PutAnchor(ctx, project, row)
	})
}

// Anchors is spec.EngineAnchors' Anchors, recorded.
func (w engineAnchorsEdge) Anchors(ctx context.Context, project, machine string) ([]spec.AnchorRow, error) {
	var out []spec.AnchorRow
	err := w.r.CallContext(ctx, w.adapter, "anchors", project, func() (Sent, error) {
		var err error
		out, err = w.anchors.Anchors(ctx, project, machine)
		return Sent{}, err
	})
	return out, err
}
