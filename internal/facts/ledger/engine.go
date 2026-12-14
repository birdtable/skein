package ledger

// The ledger skein-engine keeps: a line is sent to it unsealed, and its one
// writer chains it. A read is this machine's chain of the fleet, held
// between reads and asked only for what is past it, and handed to every
// reader as it is held, with no copy.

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
	held map[[2]string]chain // by state folder and fleet
}

// chain is what was last read of one: the lines in it, and how many lines
// of its text did not read.
type chain struct {
	lines []Line
	bad   int
}

var errNoFleet = errors.New("it names no fleet, and the ledger is kept by fleet")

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
		e.Lost("not recorded in the ledger: " + why)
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
		return fmt.Errorf("a ledger line of %d bytes is past the %d kept", len(b), MaxLine)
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

// Lines is this machine's chain of project, oldest first. An engine that is
// not up is an error, whatever was read before.
//
// The lines are the held chain's own, cut to their length: a later read
// appends past them, never into them, and an append of the reader's own
// makes a copy. A reader reads them and never writes into one: a copy of
// the whole chain for each reader was most of a worker's CPU, in GC, once a
// fleet's ledger ran to tens of thousands of lines.
func (e *Engine) Lines(d paths.Dirs, project string) ([]Line, int, error) {
	c, err := e.read(context.Background(), d, project) //nolint:forbidigo // go.concurrency.1: the client bounds the read; Book's Lines hands in no context
	if err != nil {
		return nil, 0, err
	}
	return slices.Clip(c.lines), c.bad, nil
}

// LinesAfter is this machine's chain of project past its first after
// lines, and how many it holds in all: what a poll that holds after lines
// asks, the held chain's own lines as Lines hands them. A chain of no more
// than after lines hands back none.
func (e *Engine) LinesAfter(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error) {
	c, err := e.read(context.Background(), d, project) //nolint:forbidigo // go.concurrency.1: the client bounds the read, as Lines'
	if err != nil {
		return nil, 0, 0, err
	}
	if after < len(c.lines) {
		tail = slices.Clip(c.lines[max(after, 0):])
	}
	return tail, len(c.lines), c.bad, nil
}

// LinesPast is this machine's chain of project past its first after lines,
// asked alone: from the after-th line on, holding nothing, so a process that
// was told where the chain stood learns whether it moved without asking for
// it whole. The chain's seqs run from 1 with no gap, so the after-th line is
// seq after. A chain shorter now, or one with a line past it that does not
// read, is total 0: moved, for a caller to read it again.
func (e *Engine) LinesPast(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error) {
	if d.State == "" {
		return nil, 0, 0, errNoState
	}
	if project == "" {
		return nil, 0, 0, errNoFleet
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

// read is the fleet's chain as it stands: what is held, and what is past
// it. The engine is asked from the last line held on, and an answer that
// does not start with that line is another chain, read from its start.
func (e *Engine) read(ctx context.Context, d paths.Dirs, project string) (chain, error) {
	if d.State == "" {
		return chain{}, errNoState
	}
	if project == "" {
		return chain{}, errNoFleet
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	key := [2]string{d.State, project}
	was, ok := e.held[key]
	if ok && was.bad == 0 && len(was.lines) > 0 {
		last := was.lines[len(was.lines)-1]
		got, err := e.ask(ctx, d, project, uint64(max(last.Seq-1, 0)))
		if err != nil {
			return chain{}, err
		}
		if len(got.lines) > 0 && got.lines[0].Hash == last.Hash && got.bad == 0 {
			was.lines = append(was.lines, got.lines[1:]...)
			e.held[key] = was
			return was, nil
		}
	}
	got, err := e.ask(ctx, d, project, 0)
	if err != nil {
		return chain{}, err
	}
	if e.held == nil {
		e.held = map[[2]string]chain{}
	}
	e.held[key] = got
	return got, nil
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
