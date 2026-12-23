package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// countedLines is pasting with the lines each ask outside the worker hands
// back counted too: what a send's asks of the ledger cost.
type countedLines struct {
	pasting
	lines *atomic.Int64
}

func (c countedLines) Lines(d paths.Dirs, project string) ([]ledger.Line, int, error) {
	lines, bad, err := c.pasting.Lines(d, project)
	c.add(len(lines))
	return lines, bad, err
}

func (c countedLines) LinesAfter(d paths.Dirs, project string, after int) ([]ledger.Line, int, int, error) {
	return c.LinesPast(d, project, after)
}

func (c countedLines) LinesPast(d paths.Dirs, project string, after int) ([]ledger.Line, int, int, error) {
	was := c.past.Load()
	tail, total, bad, err := c.pasting.LinesPast(d, project, after)
	if c.worker.Load() {
		c.past.Store(was) // the worker's asks are its own rounds'
	}
	c.add(len(tail))
	return tail, total, bad, err
}

func (c countedLines) add(n int) {
	if !c.worker.Load() {
		c.lines.Add(int64(n))
	}
}

// planted is the text of a ledger of n of acme's rounds, sealed as its
// writer seals them, for one write: each line appended reads the last again.
func planted(t *testing.T, n int) []byte {
	t.Helper()
	var text []byte
	last := ledger.Genesis
	for i := range n {
		l, err := ledger.Seal(last, ledger.Line{Schema: ledger.Schema, Seq: int64(i + 1), PrevHash: last, Project: "acme", Action: ledger.Watch, Reason: "a round"})
		if err != nil {
			t.Fatal(err)
		}
		one, err := l.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		last, text = l.Hash, append(append(text, one...), '\n')
	}
	return text
}

// countedEvents is an event source that holds none, its reads counted.
type countedEvents struct{ reads *atomic.Int64 }

func (c countedEvents) Between(string, time.Time, time.Time) (spec.SpoolRead, error) {
	c.reads.Add(1)
	return spec.SpoolRead{}, nil
}

// sendCost is what one posted send asked: how often it read the whole
// ledger, how often past a place, the lines it was handed, how often it read
// the hook events, and what it said.
type sendCost struct {
	whole, past, lines, events int64
	out                        string
}

// postedSend is one posted send, from an agent outside builder's chain, in
// a process of its own, its index of the ledger cold, over a fleet whose
// ledger holds history lines and, where world, whose worker kept a world.
// first runs in that process before the send, its asks counted too; worker
// is true while the Engine's worker runs, whose asks are its own.
func postedSend(t *testing.T, history int, world bool, first ...func(file string, worker *atomic.Bool)) sendCost {
	t.Helper()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	swap(t, &deliveredWithin, 0)
	swap(t, &focusYoung, time.Hour) // a send under the race detector takes longer than its two seconds
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	kept.Edit(envDirs(t), func([]byte) []byte { return planted(t, history) })
	var worker atomic.Bool
	var whole, past, lines, events atomic.Int64
	t.Cleanup(derived.Register())
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	ledger.Use(countedLines{pasting{kept, &worker, &whole, &past}, &lines})
	t.Cleanup(func() { ledger.Use(kept) })
	ctx := context.Background()
	if world {
		keptRound(t, p, &worker)
	}
	door := &fakeDoor{upAt: 1}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		worker.Store(true)
		defer worker.Store(false)
		was := events.Load()
		done := doCommand(ctx, p.file, c)
		events.Store(was) // the worker's reads are its own
		return done, true
	}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return countedEvents{&events} }))
	t.Setenv("SKEIN_AGENT", "hub")
	out, code := capture(t, func() int {
		for _, f := range first {
			f(p.file, &worker)
		}
		return Send(SendOptions{File: p.file, Name: "builder", Text: "take the next"})
	})
	if code != 0 || !strings.Contains(out, "posted to builder's inbox") {
		t.Fatalf("the send: exit %d\n%s", code, out)
	}
	return sendCost{whole.Load(), past.Load(), lines.Load(), events.Load(), out}
}

// A send that posts, in a process of its own, plans from the world the
// Engine's worker kept, though its note's own lines are in the ledger past
// it; it asks for the ledger once, past the worker's place, and is handed
// the same few lines whatever history the fleet has; and it reads the
// operator's focus once.
//
// What it costs when this fails: a send's own line says the fleet moved, so
// every note any agent sends reads the whole fleet live and asks the Engine
// for the ledger five times, and for eight hours of turns twice.
func TestAPostedSendAsksTheLedgerOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, the binary's Book and con.DryRun()
	var handed []int64
	for _, history := range []int{100, 10_000} { //nolint:paralleltest // serial: as above
		t.Run(fmt.Sprintf("%d lines", history), func(t *testing.T) {
			c := postedSend(t, history, true)
			handed = append(handed, c.lines)
			if c.whole != 0 || c.past != 1 {
				t.Errorf("the send read the whole ledger %d times and past a place %d times, want none and once\n%s", c.whole, c.past, c.out)
			}
			if c.events != 1 {
				t.Errorf("the send read the hook events %d times, want once", c.events)
			}
			if !strings.Contains(c.out, "as the Engine's worker read it") {
				t.Errorf("the send did not plan from the world the worker kept:\n%s", c.out)
			}
		})
	}
	if len(handed) != 2 || handed[0] != handed[1] || handed[0] == 0 {
		t.Errorf("a send was handed %v lines over a history of 100 and one of 10,000, want the same few", handed)
	}
}

// worldReadings is an Engine that hands on the world the fleet's worker kept,
// with a report of a queued builder, the asks outside the worker counted.
type worldReadings struct {
	ReadingRows
	d      paths.Dirs
	worker *atomic.Bool
	asks   *atomic.Int64
}

func (k worldReadings) Reading(_ context.Context, project string) (spec.EngineReading, error) {
	if !k.worker.Load() {
		k.asks.Add(1)
	}
	s, err := loop.Kept(k.d, project)
	if err != nil {
		return spec.EngineReading{}, err
	}
	world, err := json.Marshal(s) //nolint:forbidigo // the reading the Engine keeps, as its worker writes it
	if err != nil {
		return spec.EngineReading{}, err
	}
	report, err := json.Marshal(StatusReport{Schema: 1, Project: project, Agents: []AgentStatus{{Name: "builder", State: "queued"}}}) //nolint:forbidigo // as above
	return spec.EngineReading{At: s.At, World: world, Report: report}, err
}

// The count line a send opens on costs the Engine one ask, its reading: the
// guards that hold a start are that reading's own, and the send plans from the
// same reading, so the two ask for it once and for the ledger once.
//
// What it costs when this fails: every note an agent sends asks for the
// fleet's reading twice and for its ledger three times, on a fleet that sends
// all day.
func TestASendAndItsCountLineAskForOneReadingAndOneLedger(t *testing.T) { //nolint:paralleltest // serial: as above, and it swaps EngineReadings
	var asks atomic.Int64
	c := postedSend(t, 100, true, func(file string, worker *atomic.Bool) {
		at := worldReadings{d: envDirs(t), worker: worker, asks: &asks}
		swap(t, &EngineReadings, func(string) ReadingRows { return at })
		t.Cleanup(spec.RegisterReadings(func(string) spec.Readings { return at }))
		// a round's line past the world kept, which a count line that read the ledger would move this process's index over
		if err := ledger.Append(envDirs(t), ledger.Line{Project: "acme", Action: ledger.Watch, Reason: "a round"}); err != nil {
			t.Error(err)
		}
		AnswerFirst(t.Context(), envDirs(t), RosterAsk{File: file}, file)
	})
	if !strings.Contains(c.out, "acme   nothing running · 1 queued") || !strings.Contains(c.out, "as the Engine's worker read it") {
		t.Errorf("the send has no count line, or did not plan from the world kept:\n%s", c.out)
	}
	if n := asks.Load(); n != 1 || c.whole != 0 || c.past != 1 {
		t.Errorf("asked for the reading %d times, the whole ledger %d and past a place %d, want 1, 0 and 1\n%s", n, c.whole, c.past, c.out)
	}
}

// A send with no world kept, its worker new or down, has no place in the
// ledger to ask past: it reads the ledger whole, and once.
//
// What it costs when this fails: a send on such a fleet asks for every line
// of its history up to twice for each of its readers.
func TestAPostedSendWithNoWorldKeptReadsTheLedgerOnce(t *testing.T) { //nolint:paralleltest // serial: as above
	if c := postedSend(t, 100, false); c.whole != 1 || c.past != 0 {
		t.Errorf("the send read the whole ledger %d times and past a place %d times, want once and none\n%s", c.whole, c.past, c.out)
	}
}
