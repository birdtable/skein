package databaseclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrAgent is a start refused because an agent's command asked: a person's
// command or the Engine starts skein-database.
var ErrAgent = errors.New("skein-database isn't running, and an agent's command never starts it: a person's command or the Engine does")

const (
	poll = 100 * time.Millisecond
	// mostLook is the most one look at the program counts for: a look can
	// take no longer awake, so what is past it the machine slept.
	mostLook = healthWait + time.Second
	upWait   = 2 * time.Minute // for all of Up, in time awake
	tries    = 3               // starts that ended with the lock free, before Up says why
)

// A Starter has the user's one skein-database answer. A person's command and
// the Engine both start it through one.
type Starter struct {
	State string
	Agent string // the agent whose command this is, "" for a person's or the Engine's
	// Start starts the program, and End ends the process the lock names,
	// where it is still the one that started at start.
	Start func() (spec.EngineStarted, error)
	End   func(pid int, start string) error
	// HungAfter is spec.DatabaseHungAfter where 0.
	HungAfter time.Duration
}

// Up answers a Program that answered, its connection open, starting
// the program where none runs. Two that ask at once each may start one, and
// the lock lets one of them run. One that is ending is waited for. A holder
// of the lock that answers nothing and notes no new step for HungAfter,
// counted in time awake, is ended, and another started.
func (s Starter) Up(ctx context.Context) (*Program, error) {
	p := At(s.State)
	if err := s.up(ctx, p); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (s Starter) up(ctx context.Context, p *Program) error {
	var a attempt
	began := time.Now()
	for {
		_, err := p.Health(ctx)
		if err == nil || !errors.Is(err, ErrNoAnswer) {
			return err
		}
		if err := s.step(&a); err != nil {
			return err
		}
		if a.total >= upWait {
			return fmt.Errorf("skein-database was waited for %s: %w", upWait, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
		a.passed(min(time.Since(began), mostLook))
		began = time.Now()
	}
}

// An attempt is what one Up has seen and done so far.
type attempt struct {
	seen   holder
	quiet  time.Duration // since seen changed
	total  time.Duration
	child  *spec.EngineStarted // the one it started, until its end is seen
	failed int                 // how many it started ended with the lock free
}

func (a *attempt) passed(d time.Duration) { a.quiet, a.total = a.quiet+d, a.total+d }

// step does what the lock asks for while nothing answers: it ends a holder
// that hangs, and starts the program where nobody holds the lock.
func (s Starter) step(a *attempt) error {
	now, err := s.holder()
	if err != nil {
		return err
	}
	if err := a.childEnded(now.held); err != nil {
		return err
	}
	switch {
	case now != a.seen:
		a.seen, a.quiet = now, 0
	case now.held && a.quiet >= s.hungAfter():
		if err := s.end(now); err != nil {
			return err
		}
		a.quiet = 0
	}
	if now.held || a.child != nil {
		return nil
	}
	if s.Agent != "" {
		return ErrAgent
	}
	ran, err := s.Start()
	if err != nil {
		return fmt.Errorf("skein-database could not be started: %w", err)
	}
	a.child = &ran
	return nil
}

// childEnded lets go of a child that ended, and answers why once tries of
// them did with the lock free: one that ended while another holds the lock
// lost a race, which is no failure.
func (a *attempt) childEnded(held bool) error {
	if a.child == nil || !ended(a.child.Ended) {
		return nil
	}
	if !held {
		a.failed++
	}
	if a.failed == tries {
		return whyEnded(a.child)
	}
	a.child = nil
	return nil
}

func (s Starter) hungAfter() time.Duration {
	if s.HungAfter > 0 {
		return s.HungAfter
	}
	return spec.DatabaseHungAfter
}

// end ends h, which hangs. An agent's command ends nothing.
func (s Starter) end(h holder) error {
	hung := fmt.Sprintf("skein-database, process %d, answers nothing and has made no progress for %s (%s)", h.pid, s.hungAfter(), h.step)
	if s.Agent != "" {
		return errors.New(hung + ", and an agent's command never ends it")
	}
	if h.pid == 0 {
		return errors.New(hung + ", and its lock names no process to end")
	}
	if err := s.End(h.pid, h.start); err != nil {
		return fmt.Errorf("%s: %w", hung, err)
	}
	return nil
}

// A holder is what the lock says now: whether a process holds it, and its
// note. The zero holder is a free lock.
type holder struct {
	held        bool
	pid         int
	start, step string
}

func (s Starter) holder() (holder, error) {
	path := filepath.Join(s.State, spec.DatabaseLockName)
	_, held, err := lock.Probe(path, path+".note") //nolint:errcheck // the blank is the lock's holder, a type that is an error too; Holder reads it with its note
	if err != nil {
		return holder{}, fmt.Errorf("skein-database's lock %s can't be read: %w", path, err)
	}
	if !held {
		return holder{}, nil
	}
	by, raw, err := lock.Holder(path + ".note")
	if err != nil {
		return holder{}, fmt.Errorf("skein-database's lock %s: its note can't be read: %w", path, err)
	}
	var said spec.DatabaseHold
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &said) //nolint:errcheck // a note that says nothing names no start, and nothing is ended by it
	}
	return holder{held: true, pid: by.By, start: said.Start, step: said.Step}, nil
}

func ended(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// whyEnded is a program that ended each time it was started, in the words it
// left.
func whyEnded(ran *spec.EngineStarted) error {
	if ran.Said != nil {
		if line, file := ran.Said(); line != "" {
			return fmt.Errorf("skein-database ended as it started: %s (%s)", line, file)
		}
	}
	return errors.New("skein-database ended as it started, and left no word why")
}
