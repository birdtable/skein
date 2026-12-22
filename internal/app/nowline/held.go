package nowline

// A worker's NOW lines are held and written together: a line handed to the
// worker is kept on the machine, in the folder a line the forge would not
// take waits in, and the worker's writer writes what waits there every
// minute, one commit a file, in the order the lines were held. A line
// waits a minute at most, as long as the floor of the worker's rounds, and
// one the forge fails on waits for the next write.

import (
	"cmp"
	"context"
	"errors"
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
// them through forge every r.Every until ctx ends or stop is called, saying
// with say what it could not write; stop returns once it has ended. With no
// forge, or no folder to hold lines in, it starts nothing. A line sent is
// held for it where its context is Holding's.
func Writing(ctx context.Context, forge spec.Forge, r Runs, say func(format string, a ...any)) (stop func()) {
	if forge == nil || r.Kept.Dir == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	ended := make(chan struct{})
	step.Go(ctx, func() {
		defer close(ended)
		r.writes(ctx, forge, say)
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
// earlier one held, until ctx ends.
func (r Runs) writes(ctx context.Context, forge spec.Forge, say func(format string, a ...any)) {
	every := cmp.Or(r.Every, Every)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if _, err := Flush(ctx, forge, r); err != nil && ctx.Err() == nil {
			say("the run log's held lines: %v; written again in %s", err, every)
		}
	}
}

// Send is a's line held for the writer where ctx's worker runs one
// (Holding), and its commit "", or written now as Write writes it where none
// runs or the line could not be held.
func Send(ctx context.Context, forge spec.Forge, r Runs, a Ask) (Line, string, error) {
	if ctx.Value(writing{}) == nil {
		return Write(ctx, forge, r, a)
	}
	l := Plan(r, a)
	e := runlog.Entry{Repo: r.Repo, Runs: r.Folder, File: l.File, Text: l.Text, Message: message(a.Who), Team: a.Team, Who: a.Who}
	if err := r.Kept.Keep(e); err != nil {
		return Write(ctx, forge, r, a)
	}
	return l, "", nil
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
// already. A line written is let go; one whose file the forge failed on
// stays held. It is how many lines it wrote, and what it could not write.
func Flush(ctx context.Context, forge spec.Forge, r Runs) (int, error) {
	if r.Budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.Budget)
		defer cancel()
	}
	held, err := r.Kept.Waiting()
	errs := []error{err}
	files, order := map[string]*batch{}, []string(nil)
	teams := map[string]string{} // a day's own log and a team, to the team's file
	for _, h := range held {
		file := h.File
		if h.Team != "" {
			k := h.Repo + "\x00" + h.File + "\x00" + h.Team
			if _, ok := teams[k]; !ok {
				teams[k] = teamFile(ctx, forge, h.Repo, h.File, h.Team)
			}
			file = teams[k]
		}
		k := h.Repo + "\x00" + file
		b := files[k]
		if b == nil {
			b = &batch{e: runlog.Entry{Repo: h.Repo, Runs: h.Runs, File: file, Once: true, Pause: r.Pause}}
			files[k], order = b, append(order, k)
		}
		b.texts, b.held = append(b.texts, h.Text), append(b.held, h)
		if h.Who != "" && !slices.Contains(b.who, h.Who) {
			b.who = append(b.who, h.Who)
		}
	}
	n := 0
	for _, k := range order {
		b := files[k]
		b.e.Message = batchMessage(b)
		if _, err := runlog.AppendAll(ctx, forge, b.e, b.texts, r.Retries); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, h := range b.held {
			errs = append(errs, r.Kept.Done(h))
		}
		n += len(b.texts)
	}
	return n, errors.Join(errs...)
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
