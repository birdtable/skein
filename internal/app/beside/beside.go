// Package beside runs a fleet worker's slow work beside its rounds: work
// that walks a tree or a history, which a round hands off and never waits on.
// Each piece has a name, runs one at a time for that name, under a bound of
// its own that cancels its context (it never ends the process, as the round's
// watchdog does), and is kept, its start, its end and what it came to, in
// the fleet's folder of skein's cache, where status reads what runs and since
// when.
package beside

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
)

// kept is the name the pieces are kept under, in the fleet's folder of
// skein's cache (facts/derived).
const kept = "beside.json"

// A Piece is one run of a piece of background work: its name, when it
// started, its bound, and once it ended, when, and what it came to: Result
// its own words, Failed why it failed, Cut set where its bound or the
// worker's end stopped it first.
type Piece struct {
	Name    string        `json:"name"`
	Started time.Time     `json:"started"`
	Bound   time.Duration `json:"bound"`
	Ended   *time.Time    `json:"ended,omitempty"`
	Result  string        `json:"result,omitempty"`
	Failed  string        `json:"failed,omitempty"`
	Cut     bool          `json:"cut,omitempty"`
}

// Running is whether the piece has not ended.
func (p Piece) Running() bool { return p.Ended == nil }

// Work is a piece's work: it stops when ctx ends, keeping what it has, and
// answers what it came to in a few words.
type Work func(ctx context.Context) (string, error)

// A Runner runs a fleet's pieces of background work, one at a time for each
// name, and keeps the last run of each where status reads it. A worker makes
// one for its life; Wait waits for every piece to end.
type Runner struct {
	dirs  paths.Dirs
	fleet string
	now   func() time.Time
	say   func(format string, a ...any)
	began time.Time

	mu     sync.Mutex
	pieces map[string]Piece
	ended  sync.WaitGroup
}

// New is fleet's Runner under d, its times from now and its lines said
// through say. A piece an earlier worker left running is kept as ended with
// that worker, now: no process runs it any longer.
func New(ctx context.Context, d paths.Dirs, fleet string, now func() time.Time, say func(format string, a ...any)) *Runner {
	r := &Runner{dirs: d, fleet: fleet, now: now, say: say, began: now(), pieces: map[string]Piece{}}
	held, _ := Kept(d, fleet) //nolint:errcheck // a record that does not read is none: the next piece writes it again
	for _, p := range held {
		if p.Running() {
			at := now()
			p.Ended, p.Cut, p.Failed = &at, true, "its loop ended before it did"
		}
		r.pieces[p.Name] = p
	}
	r.keep(ctx)
	return r
}

// Began is when the Runner was made, as its fleet's loop began.
func (r *Runner) Began() time.Time { return r.began }

// Start runs work as the piece name, beside the caller, under bound, and
// answers at once: false, with nothing started, where a piece of that name
// still runs. The piece's context ends at bound or when ctx does.
func (r *Runner) Start(ctx context.Context, name string, bound time.Duration, work Work) bool {
	r.mu.Lock()
	if p, ok := r.pieces[name]; ok && p.Running() {
		r.mu.Unlock()
		return false
	}
	p := Piece{Name: name, Started: r.now(), Bound: bound}
	r.pieces[name] = p
	r.mu.Unlock()
	r.keep(ctx)
	r.ended.Add(1)
	step.Go(ctx, func() { r.run(ctx, p, work) })
	return true
}

// run is one piece: its work under its bound, then its end kept and said.
func (r *Runner) run(ctx context.Context, p Piece, work Work) {
	defer r.ended.Done()
	wctx, cancel := context.WithTimeout(ctx, p.Bound)
	defer cancel()
	var result string
	err := step.Guard(ctx, func() (err error) {
		result, err = work(wctx)
		return err
	})()
	at := r.now()
	p.Ended, p.Result = &at, result
	if err != nil {
		p.Failed = err.Error()
	}
	p.Cut = wctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) // work may end a little before its bound, for it
	r.mu.Lock()
	r.pieces[p.Name] = p
	r.mu.Unlock()
	r.keep(ctx)
	if r.say != nil {
		r.say("%s", Said(p))
	}
}

// Said is a piece's line, as it ended or as it runs.
func Said(p Piece) string {
	took := ""
	if p.Ended != nil {
		took = p.Ended.Sub(p.Started).Round(time.Second).String()
	}
	switch {
	case p.Running():
		return fmt.Sprintf("%s running since %s", p.Name, p.Started.UTC().Format("15:04Z"))
	case p.Cut:
		return fmt.Sprintf("%s stopped at its bound, %s, after %s%s", p.Name, p.Bound, took, also(p.Result, p.Failed))
	case p.Failed != "":
		return fmt.Sprintf("%s failed after %s: %s", p.Name, took, p.Failed)
	}
	return fmt.Sprintf("%s ended after %s%s", p.Name, took, also(p.Result, ""))
}

// also is a piece's result and failure, each after a colon where it has one.
func also(result, failed string) string {
	var b strings.Builder
	for _, s := range []string{result, failed} {
		if s != "" {
			b.WriteString(": " + s)
		}
	}
	return b.String()
}

// Wait waits for every piece started to end.
func (r *Runner) Wait() { r.ended.Wait() }

// keep writes every piece's last run where status reads it. A record not
// kept is status's "none running": the work itself is not touched.
func (r *Runner) keep(ctx context.Context) {
	r.mu.Lock()
	out := make([]Piece, 0, len(r.pieces))
	for _, p := range r.pieces {
		out = append(out, p)
	}
	r.mu.Unlock()
	slices.SortFunc(out, func(a, b Piece) int { return strings.Compare(a.Name, b.Name) })
	_ = step.Act(ctx, func(context.Context) error { return derived.Keep(r.dirs, r.fleet, kept, out) }) //nolint:errcheck // a lost record is status's "none running"; the next piece writes it again
}

// Kept is fleet's pieces as its worker last kept them, by name; none kept
// is none, without an error.
func Kept(d paths.Dirs, fleet string) ([]Piece, error) {
	var out []Piece
	err := derived.Read(d, fleet, kept, &out)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, derived.ErrNoCache) {
		return nil, nil
	}
	return out, err
}
