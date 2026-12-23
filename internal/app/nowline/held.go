package nowline

// A worker's NOW lines are held and written together: a line handed to the
// worker is kept on the machine, in the folder a line the forge would not
// take waits in, and the worker's writer writes what waits there every
// Every, one commit a file, in the order the lines were held. A line the
// forge fails on, or that the hour has no calls left for, waits for the next
// write.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// writing marks a context whose worker runs a writer: a line sent is held.
type writing struct{}

// Writing starts the writer of the lines held for r's project, which writes
// them through forge every r.Every until ctx ends or stop is called, and at
// once where some were held before it started, saying
// with say what it could not write; stop returns once it has ended. With no
// forge, or no folder to hold lines in, it starts nothing. A line sent is
// held for it where its context is Holding's.
func Writing(ctx context.Context, forge spec.Forge, r Runs, say func(format string, a ...any)) (stop func()) {
	if forge == nil || r.Kept.Dir == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	ended, left := make(chan struct{}), !r.noneHeld() // read before a caller can hold one of its own
	step.Go(ctx, func() {
		defer close(ended)
		r.writes(ctx, forge, left, say)
	})
	return func() { cancel(); <-ended }
}

// Holding is ctx marked so that Send holds a line, for the writer Writing
// starts with the same forge and r: ctx as it is where that starts none, and
// Send writes each line at once.
func Holding(ctx context.Context, forge spec.Forge, r Runs) context.Context {
	if forge == nil || r.Kept.Dir == "" {
		return ctx
	}
	return context.WithValue(ctx, writing{}, true)
}

// writes is the writer: a write every r.Every, of what this worker or an
// earlier one held, until ctx ends, the first at once where left.
func (r Runs) writes(ctx context.Context, forge spec.Forge, left bool, say func(format string, a ...any)) {
	every := cmp.Or(r.Every, Every)
	t := time.NewTicker(every)
	defer t.Stop()
	told := false
	for first := left; ; first = false {
		if !first {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
		_, err := Flush(ctx, forge, r)
		switch {
		case ctx.Err() != nil:
		case err == nil || r.noneHeld():
			if err != nil {
				say("the run log's held lines: %v", err)
			}
			told = false
			if cerr := r.Kept.Recovered(); cerr != nil {
				say("the run log is written again, and its mark stays: %v", cerr)
			}
		default:
			say("the run log's held lines: %v; written again in %s", err, every)
			told = r.failed(ctx, err, told, say)
		}
	}
}

// failed marks a write that failed with err, and tells the lead once the
// held lines have waited LeadAfter and they are not told already; where the
// mark can't be written, how long they waited is not known and the lead is
// told at once. It is whether the lead is told now.
func (r Runs) failed(ctx context.Context, err error, told bool, say func(format string, a ...any)) bool {
	since, ferr := r.Kept.Failed(time.Now(), err.Error())
	if ferr != nil {
		say("log now can't be told the run log fails: %v", ferr)
	}
	if told || r.Stuck == nil || ferr == nil && time.Since(since) < cmp.Or(r.LeadAfter, LeadAfter) {
		return told
	}
	if serr := r.Stuck(ctx, r.waitingFor(), since, err.Error()); serr != nil {
		say("the lead is not told the run log fails, and is told after the next write: %v", serr)
		return false
	}
	return true
}

// LeadAfter is how long the held lines go unwritten before their lead is
// told: two of the writer's turns, so that one failed write tells nobody.
const LeadAfter = 2 * Every

// ErrStuck is a line held for a writer whose writes are failing.
var ErrStuck = errors.New("held, not written")

// noneHeld is whether no line that reads still waits: what failed then is
// not the run log's write.
func (r Runs) noneHeld() bool {
	held, err := r.Kept.Waiting() // the files that do not read are not lines
	return len(held) == 0 && !runlog.Unlisted(err)
}

// waitingFor is whose lines are held.
func (r Runs) waitingFor() []string {
	held, _ := r.Kept.Waiting() //nolint:errcheck // Flush said what does not read
	var who []string
	for _, h := range held {
		if h.Who != "" && !slices.Contains(who, h.Who) {
			who = append(who, h.Who)
		}
	}
	return who
}

// Send is a's line held for the writer where ctx's worker runs one
// (Holding), and its commit "", or written now as Write writes it where none
// runs or the line could not be held.
func Send(ctx context.Context, forge spec.Forge, r Runs, a Ask) (Line, string, error) {
	if ctx.Value(writing{}) == nil {
		return Write(ctx, forge, r, a)
	}
	l, err := Hold(r, a, "")
	if err != nil {
		return Write(ctx, forge, r, a)
	}
	if since, why, failing := r.Kept.Failing(); failing {
		return l, "", fmt.Errorf("%w: the run log has not been written since %s: %s", ErrStuck, since.UTC().Format("15:04Z"), why)
	}
	return l, "", nil
}

// Hold keeps a's line on the machine for the fleet's next writer, why being
// what keeps it from being written now, "" for nothing.
func Hold(r Runs, a Ask, why string) (Line, error) {
	l := Plan(r, a)
	return l, r.Kept.Keep(runlog.Entry{Repo: r.Repo, Runs: r.Folder, File: l.File, Text: l.Text, Message: message(a.Who), Team: a.Team, Who: a.Who, Why: why})
}

// message is the commit's message for who's line.
func message(who string) string { return "Run log: " + who + "'s NOW line" }

// batch is the held lines of one file: the write, its lines in order, the
// held entries they came from and whose they are.
type batch struct {
	e     runlog.Entry
	texts []string
	held  []runlog.Entry
	who   []string
}

// Flush writes every line held in r.Kept, in the order held, one commit a
// file: a team's line goes to its team's day log where the day's is there
// already. A line written is let go; one whose file the forge failed on, or
// that the hour has no calls left for, stays held. It is how many lines it
// wrote, and what it could not write.
func Flush(ctx context.Context, forge spec.Forge, r Runs) (n int, err error) {
	if r.Budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.Budget)
		defer cancel()
	}
	held, err := r.Kept.Waiting()
	if len(held) == 0 {
		return 0, err
	}
	ctx, t := r.turn(ctx)
	if full := t.room(flushCalls(held)); full != nil {
		return 0, errors.Join(err, full)
	}
	read := heads{}
	batches, berr := r.batches(ctx, forge, held, read)
	errs := []error{err, berr}
	for _, b := range batches {
		if full := t.room(writeCalls); full != nil {
			errs = append(errs, full)
			break
		}
		b.e.Message, b.e.Read = batchMessage(b), read.take(b.e)
		if _, err := runlog.AppendAll(ctx, forge, b.e, b.texts, t.retries(r.Retries)); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, h := range b.held {
			errs = append(errs, r.Kept.Done(h))
		}
		n += len(b.texts)
	}
	return n, errors.Join(append(errs, t.err)...)
}

// batches is held by the file each line goes to, in the order held, each
// repo's head read once into read for where its teams' logs are. The lines
// of a repo whose head the forge failed on are in none.
func (r Runs) batches(ctx context.Context, forge spec.Forge, held []runlog.Entry, read heads) ([]*batch, error) {
	files, order := map[string]*batch{}, []*batch(nil)
	teams := map[string]string{} // a day's own log and a team, to the team's file
	failed := map[string]error{}
	for _, h := range held {
		file := h.File
		if h.Team != "" {
			if failed[h.Repo] != nil {
				continue
			}
			commit, err := read.of(ctx, forge, h.Repo, h.File)
			if err != nil {
				failed[h.Repo] = err
				continue
			}
			k := h.Repo + "\x00" + h.File + "\x00" + h.Team
			if _, ok := teams[k]; !ok {
				teams[k] = teamFile(ctx, forge, h.Repo, h.File, h.Team, commit)
			}
			file = teams[k]
		}
		k := h.Repo + "\x00" + file
		b := files[k]
		if b == nil {
			b = &batch{e: runlog.Entry{Repo: h.Repo, Runs: h.Runs, File: file, Once: true, Pause: r.Pause}}
			files[k], order = b, append(order, b)
		}
		b.texts, b.held = append(b.texts, h.Text), append(b.held, h)
		if h.Who != "" && !slices.Contains(b.who, h.Who) {
			b.who = append(b.who, h.Who)
		}
	}
	return order, errors.Join(slices.Collect(maps.Values(failed))...)
}

// heads is each repo's head as a Flush read it: a day's log there, and the
// commit.
type heads map[string]*head

type head struct {
	file  string
	at    spec.RunLogFile
	whole bool // at is file's text, for a first write over it
}

// of is the commit at repo's head, "" where a read of file there is refused
// for good, as each read then says itself; its error is one that passes.
func (h heads) of(ctx context.Context, forge spec.Forge, repo, file string) (string, error) {
	if h[repo] == nil {
		at, err := forge.RunLog(ctx, repo, file, "")
		if errors.Is(err, spec.ErrRunLogTransient) || ctx.Err() != nil {
			return "", cmp.Or(err, ctx.Err())
		}
		h[repo] = &head{file: file, at: at, whole: err == nil}
	}
	return h[repo].at.Commit, nil
}

// take is e's file as its repo's head was read, once: the repo's first write
// moves the head.
func (h heads) take(e runlog.Entry) *spec.RunLogFile {
	at := h[e.Repo]
	if at == nil || !at.whole {
		return nil
	}
	at.whole = false
	if at.file != e.File {
		return nil
	}
	return &at.at
}

// batchMessage is b's commit message: its one line's own, or how many
// lines and whose.
func batchMessage(b *batch) string {
	if len(b.held) == 1 && b.held[0].Message != "" {
		return b.held[0].Message
	}
	m := "Run log: " + strconv.Itoa(len(b.texts)) + " NOW lines"
	if len(b.who) > 0 {
		m += ", of " + strings.Join(b.who, ", ")
	}
	return m
}
