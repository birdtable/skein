package ledger

// The ledger skein-engine keeps: a line is sent to it unsealed, and its one
// writer chains it. A read is this machine's chain of the fleet, held
// between reads and asked only for what is past it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/fact"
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

// chain is what was last read of one: its text as sent, a line each, and
// the lines in it.
type chain struct {
	text  []byte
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
func (e *Engine) Lines(d paths.Dirs, project string) ([]Line, int, error) {
	c, err := e.read(context.Background(), d, project) //nolint:forbidigo // go.concurrency.1: the client bounds the read; Book's Lines hands in no context
	if err != nil {
		return nil, 0, err
	}
	return slices.Clone(c.lines), c.bad, nil
}

// Feed notes in store what this machine's chain of project says past where
// store holds it.
func (e *Engine) Feed(ctx context.Context, store Store, d paths.Dirs, project string) error {
	c, err := e.read(ctx, d, project)
	if err != nil || len(c.text) == 0 {
		return err
	}
	return feedChain(ctx, store, "skein-engine/"+project+"/"+e.Machine(), c.text)
}

// feedChain notes in store what text, the chain named name, says past where
// store holds it.
func feedChain(ctx context.Context, store Store, name string, text []byte) error {
	size := int64(len(text))
	id := fact.Named(fact.SourceRuns, name, size, text)
	r, from := NewReader(), int64(0)
	h, ok, err := store.Resume(ctx, id)
	if err != nil {
		return err // the index could not be read: nothing is read again from 0
	}
	if ok && h.Offset <= size {
		if q, err := ResumeReader(h.State); err == nil {
			r, from = q, h.Offset
		}
	}
	return note(store, id, name, r, bytes.NewReader(text[from:]), from)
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
			was.text = append(was.text, got.text[bytes.IndexByte(got.text, '\n')+1:]...)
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

// ask reads this machine's chain of project past seq after.
func (e *Engine) ask(ctx context.Context, d paths.Dirs, project string, after uint64) (chain, error) {
	var b bytes.Buffer
	if err := e.Reads(d.State).LedgerAfter(ctx, project, e.Machine(), after, &b); err != nil {
		return chain{}, err
	}
	return chainText(b.Bytes()), nil
}

// chainText is text, a chain's lines a line each, read: a line that does not
// parse, or of a schema this skein can't read, is counted in bad.
func chainText(text []byte) chain {
	c := chain{text: text}
	for rest := c.text; len(rest) > 0; {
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
