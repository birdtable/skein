package plan

import (
	"context"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Ends wakes a round for an agent whose process ended, by the system's own
// notice of it: a crash or a kill, which no hook tells of. A round hands it
// the process of each agent it read as running (Watch).
type Ends struct {
	watch spec.ExitWatch
	say   func(error)
	gone  chan string // agents whose process had ended before it was watched

	mu sync.Mutex
	// last is the process each agent was last watched by, kept once it has
	// ended, so one end wakes one round whatever later rounds read.
	last map[string]spec.ProcExit
}

// NewEnds is Ends on watch. say is told, once, why the watch failed where it
// did: from then on no end is told of.
func NewEnds(watch spec.ExitWatch, say func(error)) *Ends {
	return &Ends{watch: watch, say: say, gone: make(chan string, 1), last: map[string]spec.ProcExit{}}
}

// Watch watches agent's process, pid as it started at start. One that has
// ended since the round read it wakes a round as one watched would. An
// error is a process that could not be watched, tried again at the next
// Watch: its end is the hook's to tell of, or the safety round's to find.
func (e *Ends) Watch(ctx context.Context, agent string, pid int, start string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	is := spec.ProcExit{PID: pid, Start: start}
	if e.last[agent] == is {
		return nil
	}
	runs, err := e.watch.Watch(pid, start)
	if err != nil {
		return err
	}
	e.last[agent] = is
	if !runs {
		step.Go(ctx, func() {
			select {
			case e.gone <- agent:
			case <-ctx.Done():
			}
		})
	}
	return nil
}

// Trigger is the trigger e's ends fire, each naming its agent. A process
// that is no longer its agent's, which has another by now, fires none.
// A watch that fails is said, and the trigger then fires only for a process
// found ended already.
func (e *Ends) Trigger(ctx context.Context, ch chan<- Event) {
	exits := e.watch.Exits()
	for {
		select {
		case <-ctx.Done():
			return
		case agent := <-e.gone:
			send(ctx, ch, ended(agent))
		case x, ok := <-exits:
			if !ok {
				if ctx.Err() != nil {
					return // it ended with the worker
				}
				e.say(e.watch.Err())
				exits = nil
				continue
			}
			if agent := e.of(x); agent != "" {
				send(ctx, ch, ended(agent))
			}
		}
	}
}

// ended is the event of agent's process ending.
func ended(agent string) Event {
	return Event{Agent: agent, What: "process.end", Why: "changed: the process of " + agent + " ended"}
}

// of is the agent whose process x is, "" for none now.
func (e *Ends) of(x spec.ProcExit) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for agent, is := range e.last {
		if is == x {
			return agent
		}
	}
	return ""
}
