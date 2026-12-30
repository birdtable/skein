package ledger

// The ledger skein-engine keeps: a line is sent to it unsealed, and its one
// writer chains it. A read is this machine's chain of the fleet. Between
// reads only where the chain stood is kept, never its lines: a read past a
// place asks only from there, and a read of the whole chain asks for it all
// and hands it to its reader, which holds it no longer than it reads it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Engine is the Book skein-engine keeps. Records and Reads are its client
// for the state folder given, Machine names this machine's chain, and Lost
// is told, in one line, of a line that was not recorded: once for each
// reason until a line is recorded again, as most writers go on regardless.
type Engine struct {
	Records func(state string) spec.LedgerRecorder
	Reads   func(state string) spec.EngineLedger
	Machine func() string
	Lost    func(line string)

	mu   sync.Mutex
	said map[string]bool
	held map[[2]string]place // by state folder and fleet
}

// place is where a chain stood at its last read: its lines, those that did
// not read, and its last line's seq and hash, which a read past it finds
// again to know the chain is the same one.
type place struct {
	lines, bad int
	seq        int64
	hash       string
}

// chain is what was last read of one: the lines in it, and how many lines
// of its text did not read.
type chain struct {
	lines []Line
	bad   int
}

var errNoFleet = errors.New("it names no fleet, and the history is kept by fleet")

// Add sends l to skein-engine, waiting up to appendWait, and returns once
// it is committed.
func (e *Engine) Add(ctx context.Context, d paths.Dirs, l Line) error {
	err := e.add(ctx, d, l)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err == nil {
		e.said = nil
		return nil
	}
	why := lostWhy(err)
	if !e.said[why] && e.Lost != nil {
		if e.said == nil {
			e.said = map[string]bool{}
		}
		e.said[why] = true
		e.Lost("not recorded in the history: " + why)
	}
	return err
}

func (e *Engine) add(ctx context.Context, d paths.Dirs, l Line) error {
	if d.State == "" {
		return errNoState
	}
	if l.Project == "" {
		return errNoFleet
	}
	if l.Machine == "" {
		l.Machine = e.Machine()
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if len(b) > MaxLine {
		return fmt.Errorf("a history line of %d bytes is past the %d kept", len(b), MaxLine)
	}
	ctx, cancel := context.WithTimeout(ctx, appendWait)
	defer cancel()
	return e.Records(d.State).RecordLine(ctx, l.Project, b)
}

// lostWhy is why a line was not recorded, an engine that is not up in
// words of its own.
func lostWhy(err error) string {
	if errors.Is(err, spec.ErrEngineDown) {
		return "skein-engine is not up"
	}
	return err.Error()
}

// Lines is this machine's chain of project, oldest first, asked whole. An
// engine that is not up is an error. The lines are the caller's: nothing
// holds them past its read.
func (e *Engine) Lines(d paths.Dirs, project string) ([]Line, int, error) {
	if err := named(d, project); err != nil {
		return nil, 0, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.whole(context.Background(), d, project) //nolint:forbidigo // go.concurrency.1: the client bounds the read; Book's Lines hands in no context
	if err != nil {
		return nil, 0, err
	}
	return slices.Clip(c.lines), c.bad, nil
}

// LinesAfter is this machine's chain of project past its first after
// lines, and how many it holds in all: what a poll that read after lines
// asks. It asks only from the after-th line on, or from the last line of
// the chain's last read where that is earlier, which it finds again to know
// the chain is the one it read: seqs run from 1 with no gap, so the after-th
// line is seq after. A chain read last with lines that did not read, a chain
// shorter now or another chain, is read whole, cut.
func (e *Engine) LinesAfter(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error) {
	if err := named(d, project); err != nil {
		return nil, 0, 0, err
	}
	ctx := context.Background() //nolint:forbidigo // go.concurrency.1: the client bounds the read, as Lines'
	e.mu.Lock()
	defer e.mu.Unlock()
	key := [2]string{d.State, project}
	was, ok := e.held[key]
	if from := min(after, was.lines); after > 0 && (!ok || was.bad == 0) {
		if !ok {
			from = after
		}
		if from > 0 {
			c, err := e.ask(ctx, d, project, uint64(from-1))
			if err != nil {
				return nil, 0, 0, err
			}
			if at, ok := c.from(from, was, ok); ok {
				e.keep(key, at)
				return slices.Clip(c.lines[min(after-from+1, len(c.lines)):]), at.lines, 0, nil
			}
		}
	}
	c, err := e.whole(ctx, d, project)
	if err != nil {
		return nil, 0, 0, err
	}
	if after < len(c.lines) {
		tail = slices.Clip(c.lines[max(after, 0):])
	}
	return tail, len(c.lines), c.bad, nil
}

// from is where the chain stands, c being its lines from the from-th on, as
// asked: false where c does not start at seq from, holds a line that did not
// read, or, where the chain was read before (known), does not hold its last
// line as that read found it.
func (c chain) from(from int, was place, known bool) (place, bool) {
	if c.bad > 0 || len(c.lines) == 0 || c.lines[0].Seq != int64(from) {
		return place{}, false
	}
	if known && was.lines >= from {
		i := was.lines - from
		if i >= len(c.lines) || c.lines[i].Seq != was.seq || c.lines[i].Hash != was.hash {
			return place{}, false
		}
	}
	last := c.lines[len(c.lines)-1]
	return place{lines: from - 1 + len(c.lines), seq: last.Seq, hash: last.Hash}, true
}

// named is nil where d and project name a chain to read.
func named(d paths.Dirs, project string) error {
	if d.State == "" {
		return errNoState
	}
	if project == "" {
		return errNoFleet
	}
	return nil
}

// LinesPast is this machine's chain of project past its first after lines,
// asked alone: from the after-th line on, holding nothing, so a process that
// was told where the chain stood learns whether it moved without asking for
// it whole. The chain's seqs run from 1 with no gap, so the after-th line is
// seq after. A chain shorter now, or one with a line past it that does not
// read, is total 0: moved, for a caller to read it again.
func (e *Engine) LinesPast(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error) {
	if err := named(d, project); err != nil {
		return nil, 0, 0, err
	}
	ctx := context.Background() //nolint:forbidigo // go.concurrency.1: the client bounds the read, as Lines'
	if after <= 0 {
		c, err := e.ask(ctx, d, project, 0)
		if err != nil {
			return nil, 0, 0, err
		}
		return slices.Clip(c.lines), len(c.lines), c.bad, nil
	}
	c, err := e.ask(ctx, d, project, uint64(after-1))
	if err != nil {
		return nil, 0, 0, err
	}
	if c.bad > 0 || len(c.lines) == 0 || c.lines[0].Seq != int64(after) {
		return nil, 0, c.bad, nil
	}
	tail = slices.Clip(c.lines[1:])
	return tail, after + len(tail), 0, nil
}

// whole is the fleet's chain, asked from its start, and where it stands
// kept. The caller holds e.mu.
func (e *Engine) whole(ctx context.Context, d paths.Dirs, project string) (chain, error) {
	c, err := e.ask(ctx, d, project, 0)
	if err != nil {
		return chain{}, err
	}
	at := place{lines: len(c.lines), bad: c.bad}
	if n := len(c.lines); n > 0 {
		at.seq, at.hash = c.lines[n-1].Seq, c.lines[n-1].Hash
	}
	e.keep([2]string{d.State, project}, at)
	return c, nil
}

// LinesPick is this machine's lines of pick, asked of skein-engine for them
// alone where its client can, else the whole chain. It leaves the place the
// whole chain is held at: what it reads is no run of the chain.
func (e *Engine) LinesPick(d paths.Dirs, project string, pick spec.LedgerPick) ([]Line, int, error) {
	if err := named(d, project); err != nil {
		return nil, 0, err
	}
	p, ok := e.Reads(d.State).(spec.EnginePicker)
	if !ok {
		return e.Lines(d, project)
	}
	var b bytes.Buffer
	engineAsks.Add(1)
	if err := p.LedgerPicked(context.Background(), project, e.Machine(), pick, &b); err != nil { //nolint:forbidigo // go.concurrency.1: the client bounds the read
		return nil, 0, err
	}
	c := chainText(b.Bytes())
	engineLines.Add(int64(len(c.lines) + c.bad))
	return c.lines, c.bad, nil
}

// keep is where the chain key stands now. The caller holds e.mu.
func (e *Engine) keep(key [2]string, at place) {
	if e.held == nil {
		e.held = map[[2]string]place{}
	}
	e.held[key] = at
}

// ask reads this machine's chain of project past seq after, counted in
// Asked.
func (e *Engine) ask(ctx context.Context, d paths.Dirs, project string, after uint64) (chain, error) {
	var b bytes.Buffer
	engineAsks.Add(1)
	if err := e.Reads(d.State).LedgerAfter(ctx, project, e.Machine(), after, &b); err != nil {
		return chain{}, err
	}
	c := chainText(b.Bytes())
	engineLines.Add(int64(len(c.lines) + c.bad))
	return c, nil
}

// engineAsks and engineLines count this process's asks of skein-engine for the ledger
// and the lines they handed back, since it started.
var engineAsks, engineLines atomic.Int64 //nolint:gochecknoglobals // a process's own counts, read by what measures its rounds

// Asked is how many times this process has asked skein-engine for the
// ledger, and how many lines the asks handed back, since it started: what a
// worker's round reads at its start and its end.
func Asked() (asks, lines int64) { return engineAsks.Load(), engineLines.Load() }

// chainText is text, a chain's lines a line each, read: a line that does not
// parse, or of a schema this skein can't read, is counted in bad.
func chainText(text []byte) chain {
	var c chain
	for rest := text; len(rest) > 0; {
		one, next, _ := bytes.Cut(rest, []byte{'\n'})
		rest = next
		var l Line
		if json.Unmarshal(one, &l) != nil || !Readable(l.Schema) {
			c.bad++
			continue
		}
		c.lines = append(c.lines, l)
	}
	return c
}
