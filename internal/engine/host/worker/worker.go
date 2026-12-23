// Package worker is the Engine's one worker per fleet: it reads the fleets
// it was handed each time they move, runs a worker for each, ends the worker of a fleet taken
// off the list, and runs a worker that ended again after a pause while its
// fleet is still listed. Each worker is a process of its own, so a fault in
// one fleet's, an exit, a panic or a fatal error, ends that process alone:
// the other fleets' workers run on, with their pids. With Workers.Inside each
// is a step of this process instead, and a panic ends that step alone; a
// fatal error of Go's own ends them all.
package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// pool is the Workers Run was handed, with the methods that run them.
type pool struct {
	spec.Workers
	// stuck is each fleet whose worker inside this process was ended with an
	// act of it still in flight, till that act has ended: no worker of the
	// fleet runs before. match alone reads and writes it.
	stuck map[string]<-chan struct{}
}

// lifetime is a worker's run's bound: it runs until it ends or is ended.
const lifetime = 100 * 365 * 24 * time.Hour

// maxOutput is the most of a worker's stdout, and of its stderr, its run
// takes: the watch writes its own lines to its log, so these streams carry
// a crash's trace. With a log, both go to it as they come and none of it
// is held here as well (proc.Cmd.Stream).
const maxOutput = 8 << 20

// stuckFor is the longest the act of a worker inside this process is waited
// for, once the worker had its grace: its fleet has no worker until the act
// has ended, and the other fleets' and the Engine's stop wait no more.
const stuckFor = 5 * time.Second

// stuckWait is how long that act is waited for where a worker's grace is
// grace: as long again, at most stuckFor, and never 0, which is no bound.
func stuckWait(grace time.Duration) time.Duration {
	return min(stuckFor, max(grace, time.Millisecond))
}

// running is one fleet's worker: its fleet, how to end it, its end,
// whether it is held, so not run again (keep), and, set as it ends, what is
// closed once its last act has ended, nil for none in flight.
type running struct {
	fleet spec.Fleet
	end   context.CancelFunc
	done  chan struct{}
	held  atomic.Bool
	quiet <-chan struct{}
}

// Run runs a worker for each fleet w.Fleets lists until ctx ends, and then
// ends every worker and waits for each. It sleeps until w.Moved tells the
// list moved or a worker is done for good, and reads the list again after
// w.Every whatever was told. A list that can't be read leaves the workers as
// they were, and is said.
func Run(ctx context.Context, w spec.Workers) error {
	c := pool{Workers: w, stuck: map[string]<-chan struct{}{}}
	if c.Inside == nil && !filepath.IsAbs(c.Program) {
		return fmt.Errorf("the worker's program %q is not a full path", c.Program)
	}
	if c.Every <= 0 || c.Again <= 0 {
		return errors.New("the list's reading and a worker's pause must each be more than zero")
	}
	if say := c.Say; say != nil {
		var mu sync.Mutex // two workers' lines, one at a time
		c.Say = func(format string, a ...any) {
			mu.Lock()
			defer mu.Unlock()
			say(format, a...)
		}
	}
	workers := map[string]*running{}
	done := make(chan struct{}, 1) // told as a worker is done, so its fleet, listed again meanwhile, has one again
	defer c.endAll(workers, done)
	tick := time.NewTicker(c.Every)
	defer tick.Stop()
	for {
		if fleets, err := c.Fleets(); err != nil {
			c.say("could not read the fleets: %v; every worker runs on as it was", err)
		} else {
			c.match(ctx, workers, fleets, done)
		}
		c.RestedAt = time.Time{} // a fleet listed later was not looked after when the last run stopped
		select {
		case <-ctx.Done():
			return nil
		case <-c.Moved:
		case <-done:
		case <-tick.C:
		}
	}
}

// endAll ends every one of workers and waits for each, telling Ending which
// it still waits for, and none once all have ended. done is told, without
// waiting, after each one's end.
func (c pool) endAll(workers map[string]*running, done <-chan struct{}) {
	for _, w := range workers {
		w.end()
	}
	told := 0
	for left := slices.Sorted(maps.Keys(workers)); ; <-done {
		left = slices.DeleteFunc(left, func(name string) bool {
			select {
			case <-workers[name].done:
				return true
			default:
				return false
			}
		})
		if c.Ending != nil && len(left) != told {
			told = len(left)
			if told == 0 {
				c.Ending(nil, 0)
				return
			}
			c.Ending(slices.Clone(left), c.within())
		}
		if len(left) == 0 {
			return
		}
	}
}

// within is the longest a worker told to end is waited for: its grace, and
// for one inside this process an act still in flight past it.
func (c pool) within() time.Duration {
	if c.Inside != nil {
		return c.Grace + stuckWait(c.Grace)
	}
	return c.Grace
}

// match starts a worker for each fleet in fleets that has none, and ends
// the worker of each fleet no longer in it, or kept with another file or
// environment than the worker runs with (serves), or, where its worker is
// held, kept now and not before or handed over again since. A worker that
// ended is forgotten, so its fleet listed again has one again. Once ctx
// has ended, no worker starts: a stop that came while match waited on a
// worker's end has ended the others too, and fleets is the list from
// before it. Each worker it starts tells done (start).
func (c pool) match(ctx context.Context, workers map[string]*running, fleets []spec.Fleet, done chan<- struct{}) {
	listed := map[string]spec.Fleet{}
	for _, f := range fleets {
		listed[f.Name] = f
	}
	for name, w := range workers {
		if !w.isDone() {
			f, ok := listed[name]
			held := w.held.Load()
			if ok && c.runsOn(w, f, held) {
				continue
			}
			if ok && held {
				c.say("%s is handed over again: its worker is held no more", name)
			} else {
				c.say("%s is off the list, or listed anew: its worker ends", name)
			}
			w.end()
			<-w.done
		}
		c.ended(workers, name)
	}
	if ctx.Err() != nil {
		return
	}
	for _, f := range fleets {
		if _, ok := workers[f.Name]; !ok {
			workers[f.Name] = c.start(ctx, f, done)
		}
	}
}

// isDone is whether w has ended.
func (w *running) isDone() bool {
	select {
	case <-w.done:
		return true
	default:
		return false
	}
}

// runsOn is whether w, held or not, stays the worker of its fleet, listed now
// as f. A hand-over while it runs is taken in here, so it starts nothing, now
// or once w is held.
func (c pool) runsOn(w *running, f spec.Fleet, held bool) bool {
	anew := held && (f.Kept && !w.fleet.Kept || f.Handed != w.fleet.Handed)
	if anew || !c.serves(w.fleet, f) {
		return false
	}
	if !held {
		w.fleet.Handed = f.Handed
	}
	return true
}

// start runs a worker for f until ctx ends or it is ended, and tells done,
// without waiting, once it is done.
func (c pool) start(ctx context.Context, f spec.Fleet, done chan<- struct{}) *running {
	if f.Kept {
		f.RestedAt = c.RestedAt
	}
	wctx, end := context.WithCancel(ctx)
	w, after := &running{fleet: f, end: end, done: make(chan struct{})}, c.stuck[f.Name]
	delete(c.stuck, f.Name)
	go func() {
		defer func() {
			close(w.done)
			select {
			case done <- struct{}{}:
			default: // a tell not taken yet stands for this one too
			}
		}()
		w.quiet = c.keep(wctx, f, &w.held, after)
	}()
	return w
}

// ended forgets name's worker, which is done, keeping what its fleet's next
// waits for.
func (c pool) ended(workers map[string]*running, name string) {
	if q := workers[name].quiet; q != nil {
		c.stuck[name] = q
	}
	c.forget(name)
	delete(workers, name)
}

// quiets waits until quiet, once the acts still in flight of a worker of f
// that ended have ended, and is false where ctx ended first. The fleet is
// said held meanwhile.
func (c pool) quiets(ctx context.Context, f spec.Fleet, ends int, quiet <-chan struct{}) bool {
	c.keeping(spec.Keeping{Fleet: f.Name, State: spec.KeepingHeld, Since: time.Now(), Ends: ends})
	c.say("%s has no worker until what its last one had begun has ended, or the Engine starts again", f.Name)
	select {
	case <-ctx.Done():
		c.gone(f, quiet)
		return false
	case <-quiet:
		return true
	}
}

// gone says f's worker is ended, for good, its fleet let go or the Engine
// stopping, and that acts of it are in flight where quiet is not nil: a stop
// waits for them no more, and closes the databases under them.
func (c pool) gone(f spec.Fleet, quiet <-chan struct{}) {
	c.forget(f.Name) // before the line, so whoever waits on the line reads it gone
	if quiet != nil {
		c.say("%s's worker is ended, and something it had begun has not", f.Name)
		return
	}
	c.say("%s's worker is ended", f.Name)
}

// keep runs f's worker, and again after each end while f is listed, until
// ctx ends. The pause is Again, doubled for each other end in Window; a
// worker that ended Most times in Window is held, said once, until ctx
// ends: its fleet handed over again has a keep of its own. It runs none before
// after, where that is not nil, and answers the same for the next keep of f:
// what is closed once the acts its last worker left in flight have ended.
func (c pool) keep(ctx context.Context, f spec.Fleet, held *atomic.Bool, after <-chan struct{}) <-chan struct{} {
	var ends []time.Time
	if after != nil && !c.quiets(ctx, f, 1, after) {
		return after
	}
	since := time.Now()
	c.keeping(spec.Keeping{Fleet: f.Name, State: spec.KeepingKept, Since: since})
	for {
		c.say("%s's worker starts", f.Name)
		why, quiet := c.once(ctx, f)
		f.RestedAt = time.Time{} // what this one did is not known
		if c.Ended != nil {
			c.Ended(f, why) // its Commands in hand answered before a worker of f runs again
		}
		if ctx.Err() != nil {
			c.gone(f, quiet)
			return quiet
		}
		ends = c.recent(append(ends, time.Now()))
		if c.Most > 0 && len(ends) >= c.Most {
			k := spec.Keeping{Fleet: f.Name, State: spec.KeepingHeld, Since: ends[len(ends)-1], Ends: len(ends)}
			held.Store(true)
			c.keeping(k)
			c.say("%s", k.Say(why, c.Window))
			<-ctx.Done()
			return quiet
		}
		if quiet != nil && !c.quiets(ctx, f, len(ends), quiet) {
			return quiet
		}
		c.keeping(spec.Keeping{Fleet: f.Name, State: spec.KeepingKept, Since: since, Ends: len(ends)})
		pause := c.Again << min(len(ends)-1, 20)
		c.say("%s's worker ended: %s; it runs again in %s", f.Name, why, pause)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
		if !c.listed(f) {
			c.say("%s is off the list: its worker does not run again", f.Name)
			return nil
		}
	}
}

// forget drops name's state from the book, for a worker that is gone.
func (c pool) forget(name string) {
	if c.Keeping != nil {
		c.Keeping.Forget(name)
	}
}

// keeping tells the book, where there is one, f's keeping state.
func (c pool) keeping(k spec.Keeping) {
	if c.Keeping != nil {
		c.Keeping.Put(k)
	}
}

// recent is ends within Window of the last, all of them with no bound.
func (c pool) recent(ends []time.Time) []time.Time {
	if c.Most <= 0 || c.Window <= 0 {
		return ends[len(ends)-1:]
	}
	last := ends[len(ends)-1]
	return slices.DeleteFunc(ends, func(t time.Time) bool { return last.Sub(t) >= c.Window })
}

// serves is whether the worker that runs with was is the worker of f as
// listed now. A fleet that is not kept is served by any worker of its name,
// since each of its Commands brings its own roster and environment; one that
// is kept, by a worker of its roster whose whole environment is the one it
// would be started with, so a fleet kept from the shell that gave it its
// worker keeps that worker.
func (c pool) serves(was, f spec.Fleet) bool {
	return was.Name == f.Name && (!f.Kept || was.File == f.File && slices.Equal(c.Env(was), c.Env(f)))
}

// listed is whether f is still on the list, its worker the one the list
// asks for. A list that can't be
// read keeps f: the worker of a fleet nobody took off runs again.
func (c pool) listed(f spec.Fleet) bool {
	fleets, err := c.Fleets()
	if err != nil {
		return true
	}
	return slices.ContainsFunc(fleets, func(l spec.Fleet) bool { return c.serves(f, l) })
}

// once runs f's worker to its end and is how it ended, and quiet, what is
// closed once its acts still in flight have ended, nil for none. A panic in this process while it
// starts or runs one is how it ended too, never the Engine's end.
func (c pool) once(ctx context.Context, f spec.Fleet) (why string, quiet <-chan struct{}) {
	defer func() {
		if r := recover(); r != nil {
			why = fmt.Sprintf("its start panicked: %v", r)
		}
	}()
	var out io.Writer
	if c.Log != nil {
		w, err := appendTo(c.Log(f))
		if err != nil {
			return "its log could not be opened: " + err.Error(), nil
		}
		defer w.Close()                //nolint:errcheck // the log of a run that ended; nothing is read from it here
		out = clock.NewStamped(w, nil) // each line of the worker's crash log carries its time in UTC
	}
	if c.Inside != nil {
		return c.inside(ctx, f, out)
	}
	cmd := c.workerCmd(f, out)
	if _, err := proc.Holds(cmd); err != nil && cmd.Grace > 0 {
		cmd.Grace = 0 // a system that holds no grace ends the worker at once
	}
	// A killed Engine runs nothing of its own after, so the system ends its
	// worker. One that can't keeps the worker, which runs without it.
	tied := cmd
	tied.EndWithParent = true
	if _, err := proc.Holds(tied); err == nil {
		cmd = tied
	}
	r, err := runAtLow(ctx, out, cmd, proc.Run)
	var ended proc.Ended
	switch {
	case errors.As(err, &ended):
		return "ended by " + ended.Why, nil
	case err != nil:
		return err.Error(), nil
	case r.Signal != nil:
		return "killed by " + r.Signal.String(), nil
	}
	return fmt.Sprintf("exit %d", r.Code), nil
}

// inside runs f's worker in this process to its end and is how it ended. A
// panic's stack goes to out, the worker's crash log, where it has one. One
// that has not returned Grace after its end is left behind, able to act no
// more (step.Run), and said; an act of it still in flight is waited for stuckWait
// more, and past that quiet is closed once it has ended.
func (c pool) inside(ctx context.Context, f spec.Fleet, out io.Writer) (why string, quiet <-chan struct{}) {
	trace := func(p *step.Panic) {
		if out != nil {
			_, _ = fmt.Fprintf(out, "%v\n%s\n", p, p.Stack) //nolint:errcheck // the crash log; a write that fails has no one to tell
		}
	}
	err := step.Run(environ.With(ctx, filepath.Dir(f.File), c.Env(f)), step.Limits{
		Grace: c.Grace, Stuck: stuckWait(c.Grace),
		After: func(p *step.Panic) {
			c.say("%s's worker panicked again: %v", f.Name, p)
			trace(p)
		},
	}, func(ctx context.Context) error { return c.Inside(ctx, f) })
	if p, ok := errors.AsType[*step.Panic](err); ok {
		trace(p)
	}
	if s, ok := errors.AsType[*step.Stuck](err); ok {
		quiet = s.Quiet
	}
	if ctx.Err() != nil && errors.Is(err, step.ErrLeft) {
		c.say("%s's worker had not returned %s after it was told to end, and is left behind", f.Name, c.Grace)
	}
	if err != nil {
		return strings.ReplaceAll(err.Error(), "\n", "; "), quiet
	}
	return "returned", nil
}

// workerCmd is the command once runs for fleet f, its crash streams to out.
// AllowBreakaway lets a session host the worker starts leave the worker's job
// and outlive it on Windows; go-proc forbids that beside any Limits, so the Cmd
// sets none (PriorityLow is a class, not a Limit).
func (c pool) workerCmd(f spec.Fleet, out io.Writer) proc.Cmd {
	return proc.Cmd{
		Path: c.Program, Args: c.Args(f), Dir: filepath.Dir(f.File), Env: c.Env(f),
		Stdout: out, Stderr: out, Stream: out != nil, Timeout: lifetime, Grace: c.Grace, MaxOutput: maxOutput,
		Priority:       proc.PriorityLow, // the worker's intake and sweeps are background: they run below the Engine's answers
		AllowBreakaway: true,
	}
}

// say is c.Say, when there is one.
func (c pool) say(format string, a ...any) {
	if c.Say != nil {
		c.Say(format, a...)
	}
}

// appendTo opens the log at path to append to, its folder made, both the
// owner's alone.
func appendTo(path string, err error) (io.WriteCloser, error) {
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // a log in skein's own state folder
}

// runAtLow runs cmd through run, and where the system refuses to start it
// below this process, before anything ran, says so in the worker's log
// (out, where it has one) and runs it at this process's own priority.
func runAtLow(ctx context.Context, out io.Writer, cmd proc.Cmd, run func(context.Context, proc.Cmd) (proc.Result, error)) (proc.Result, error) {
	r, err := run(ctx, cmd)
	if errors.Is(err, proc.ErrNotHeld) && cmd.Priority != proc.PriorityNormal {
		if out != nil {
			_, _ = fmt.Fprintf(out, "skein: this system does not start the worker below the Engine's priority (%v), so it runs at the Engine's own\n", err) //nolint:errcheck // the worker's log; a write that fails has no one to tell
		}
		cmd.Priority = proc.PriorityNormal
		return run(ctx, cmd)
	}
	return r, err
}

// commandWait is the longest one of the Engine's own commands may take, a
// start among them.
const commandWait = 10 * time.Minute

// Command runs program once with args in dir under env, for what the Engine
// does of its own as a person would. An end other than exit 0 is an error
// with the last of what it wrote.
func Command(ctx context.Context, program, dir string, args, env []string) error {
	r, err := proc.Run(ctx, proc.Cmd{Path: program, Args: args, Dir: dir, Env: env, Timeout: commandWait, MaxOutput: maxOutput})
	if err != nil {
		return err
	}
	if r.Code == 0 && r.Signal == nil {
		return nil
	}
	out := strings.TrimSpace(string(r.Stdout) + string(r.Stderr))
	return fmt.Errorf("%s ended %d: %s", strings.Join(args, " "), r.Code, out[max(0, len(out)-500):])
}
