package loop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/plan"
)

// A Request is a stand-down asked of one session.
type Request struct{ Session, By, Nonce string }

// An Event is what a stop or a park puts in the record.
type Event int

// The events.
const (
	Requested Event = iota
	Closed
	RefusedStop
	Parked
	FailedAction
)

// Stand is the machine's side of a stop and a park.
type Stand interface {
	Requests
	Sessions
	Closing
	Words
}

// Requests are the stand-downs asked.
type Requests interface {
	// Ask writes a stand-down of agent's session, and Asked reads the one
	// written. Refuse marks it refused, and Clear takes it away.
	Ask(ctx context.Context, agent, session, by string) (Request, error)
	Asked(agent string) (Request, error)
	Delivered(agent string, r Request) bool
	Refuse(ctx context.Context, agent string, r Request)
	Clear(ctx context.Context, agent string)
}

// Sessions are the agents' sessions as they run.
type Sessions interface {
	// Live is the state of agent's session, and false where it is not the
	// one session of agent's that runs.
	Live(ctx context.Context, agent, session string) (contract.State, bool)
	// Dir is where a's work is, and Session the session a stand-down of a
	// asks, "" where none is known.
	Dir(a plan.Agent) string
	Session(ctx context.Context, a plan.Agent, o plan.Observed, dir string) string
	// Rebind moves agent's record to session, where it ran elsewhere.
	Rebind(ctx context.Context, agent, session string)
	// Gone waits for a closed session's process to end.
	Gone(agent string)
}

// Closing is what a close reads and leaves behind.
type Closing interface {
	// Unsaved is why the worktree at dir may not be closed over, "" where
	// it is clean and pushed, with what was counted.
	Unsaved(ctx context.Context, dir string, made bool) (string, spec.Settled)
	// Found keeps what a stop's Unsaved just read of agent's folder with
	// what a screen shows of it.
	Found(ctx context.Context, agent, why string, s spec.Settled)
	// Stamp is how the git files a clean reading of dir rests on stat now,
	// with no program started: a print that has moved where they can't be
	// read.
	Stamp(dir string) fingerprint.Print
	// Retire takes away what the launcher made for a closed session, and
	// Prune its old scratch, s being the session as it was closed.
	Retire(ctx context.Context, h spec.Handle, s spec.Settled) error
	Prune(ctx context.Context, s Stopping, stood bool)
	// Holds is the fleet's holds, of the agents held down.
	Holds() plan.Holds
	// Log records e, done already: ctx's end does not stop it.
	Log(ctx context.Context, agent string, e Event, reason string, exit *int)
}

// Words are what the command prints, and the refusals that name the
// runtime or a launcher.
type Words interface {
	// Change says something done, Attn something to look at, and Die a
	// failure, whose exit code it answers.
	Change(format string, a ...any)
	Attn(line string)
	Die(line string) int
	// Outside refuses an agent that runs outside its launcher, and
	// ListUnread one whose runtime's session list was not read.
	Outside(agent string) string
	ListUnread(agent, why string) string
}

// A Stopping is one agent's stand-down under way: where its work is, the
// session asked, and once asked, the request.
type Stopping struct {
	Name, Dir, Session string
	// PID is the process the session runs in, 0 where none was read.
	PID     int
	Request Request
	// Handle is the launcher's handle for the session when the stop began:
	// a session that ends while the stop waits is no longer listed, and the
	// close still needs the handle.
	Handle spec.Handle
	// Made is whether the folder is a throwaway's, which skein made for it.
	Made bool
	// Failed is why the stop could not begin, or ask, "" where it did.
	Failed string
}

// A StopOutcome is how a settled stand-down ended: closed, or not, with
// why and the exit it stands for.
type StopOutcome struct {
	Closed bool
	// Stood is whether a closed session stood down: the one reading that
	// decides both whether its launcher retires what it made and the words
	// the stop prints and records for the close.
	Stood bool
	// Unsaved is whether it was left running for work not saved (R3).
	Unsaved bool
	// Unchecked is whether that is because its work could not be read, which
	// refuses as unsaved work does.
	Unchecked bool
	Why       string
	Code      int
}

// EndedWords is what a close says of a session that ended during the wait,
// a crash or a close by hand: it did not stand down.
const EndedWords = "its session ended during the wait, before it stood down"

// Said is the close's words for o: stood down clean, or that it ended first.
func (o StopOutcome) Said() string {
	if o.Stood {
		return "stood down clean"
	}
	return EndedWords
}

// CloseStopped is R3's check on a settled s and, when its tree is clean and
// pushed, the close. A refusal leaves it running.
func (c *Crew) CloseStopped(ctx context.Context, s Stopping) StopOutcome {
	why, settled := c.Stand.Unsaved(ctx, s.Dir, s.Made)
	c.Stand.Found(ctx, s.Name, why, settled)
	if why != "" {
		c.Stand.Log(ctx, s.Name, RefusedStop, "refused stop: "+why, nil)
		c.Stand.Refuse(ctx, s.Name, s.Request)
		unread := settled.Dirty == nil || *settled.Dirty == 0 && settled.Unpushed == nil
		return StopOutcome{Unsaved: true, Unchecked: unread, Why: why, Code: ending.Code(ending.Refused)}
	}
	// accepted: a session resumed outside skein becomes the record's now,
	// so its next start resumes it; a refused stop moves nothing
	c.Stand.Rebind(ctx, s.Name, s.Session)
	// read before the close ends the session it reads
	stood := c.StoodDown(ctx, s.Name, s.Request)
	h := c.World.Observed[s.Name].Handle
	if h.Key == "" {
		h = s.Handle
	}
	said := StopOutcome{Stood: stood}.Said()
	// The record already says closed: a session that ended gives its words
	// as they are, where a clean one keeps its "closed: ".
	reason := said
	if stood {
		reason = "closed: " + said
	}
	if err := step.Act(ctx, func(ctx context.Context) error { // the close and its line, neither left without the other
		if err := c.Launcher.Close(ctx, h, time.Second); err != nil {
			return err
		}
		c.Stand.Clear(ctx, s.Name)
		c.Stand.Log(ctx, s.Name, Closed, reason, nil)
		return nil
	}); err != nil {
		msg := fmt.Sprintf("%s: %s, and closing it failed: %v", s.Name, said, err)
		return StopOutcome{Why: msg, Code: c.Stand.Die(msg)}
	}
	c.Stand.Change("close %s  %s", s.Name, said)
	// Clean and pushed, and closed: what the launcher made for it goes too,
	// with R3's reading as its proof: a session that ended, not stood down,
	// keeps it. A failure leaves it for a person, and the stop stands.
	settled.Agent, settled.StoodDown = s.Name, stood
	if err := c.Stand.Retire(ctx, h, settled); err != nil {
		c.Stand.Attn(fmt.Sprintf("%s's workspace is left: %v", s.Name, err))
		if errors.Is(err, spec.ErrKept) {
			// something still holds it, said with which source: kept, not failed
			c.Stand.Log(ctx, s.Name, Closed, "kept its workspace: "+err.Error(), nil)
		} else {
			c.Stand.Log(ctx, s.Name, FailedAction, "retiring its workspace: "+err.Error(), nil)
		}
	}
	c.Stand.Prune(ctx, s, stood) // its old scratch, as skein prune takes it
	return StopOutcome{Closed: true, Stood: stood}
}

// Settled is whether the session has done what it was asked: idle with the
// request delivered, or no longer running at all. It is asked by a stop
// waiting on a stand-down, which reads the fleet again every few hundred
// milliseconds, and no held note decides one: from its first ask, the
// crew's reads ask each agent's held notes once (NotesOnce).
func (c *Crew) Settled(ctx context.Context, name string, r Request) (string, bool) {
	c.NotesOnce = true
	switch {
	case !c.World.Observed[name].Held:
		return name + "'s session has ended", true
	case c.StoodDown(ctx, name, r):
		return name + " was told, and is idle at its prompt", true
	}
	return "", false
}

// StoodDown is whether name's session stood down as asked: it runs, read
// idle at its prompt, with the request delivered. A session that ended,
// crashed or closed by hand during the wait did not, and what its
// launcher made is kept.
func (c *Crew) StoodDown(ctx context.Context, name string, r Request) bool {
	o := c.World.Observed[name]
	return o.Held && c.Stand.Delivered(name, r) && c.AskedState(ctx, name, r.Session, o.State) == contract.Idle
}

// AskedState is the state of session, the one name's stand-down asked: its
// own reading where it runs (a session resumed outside skein, which status
// reads beside the recorded one until the record moves), else what status
// read for name.
func (c *Crew) AskedState(ctx context.Context, name, session string, read contract.State) contract.State {
	if st, ok := c.Stand.Live(ctx, name, session); ok {
		return st
	}
	return read
}

// HoldStopped marks each agent a stop holds down, with why, for the plan.
func (c *Crew) HoldStopped(ctx context.Context) error {
	holds, err := c.Stand.Holds().ReadStopped() //nolint:contextcheck // the holds' calls bound their own wait
	if err != nil {
		return err
	}
	again := names.Expand(names.Tool+" {up}") + " starts it again"
	if c.Watching { // a round releases no hold, so it names what does
		again = "the rounds leave it off; " + again
	}
	releases := c.Releases && !c.Watching && !c.Handed
	for i, a := range c.Agents {
		h, ok := holds[a.Name]
		switch {
		case ok && h.For == plan.NotAsked:
			// Left off by another agent's start: down, it is on-demand, and
			// one to start for the start of the fleet, which lifts the hold.
			if !releases {
				c.Agents[i].OnDemand = true
				c.Agents[i] = c.Counted(ctx, c.Agents[i])
			}
		case ok && h.Reason == plan.Asleep:
			// Stood down idle: down, it is on-demand, and start
			// NAME wakes it.
			c.Agents[i].Asleep, c.Agents[i].OnDemand, c.Agents[i].AsleepAt = true, true, h.At
			c.Agents[i] = c.Counted(ctx, c.Agents[i])
		case ok && (h.For == plan.AskedBack || h.For == plan.EngineStop && releases):
			// An Engine stop closed it at its prompt and a start of the fleet
			// asked for it back: it is to start, on demand or not.
			c.Agents[i].Parked, c.Agents[i].OnDemand = true, false
		case ok && h.Reason == plan.Parked:
			// Closed at its prompt: down, it is on-demand, and its
			// next start resumes it.
			c.Agents[i].Parked, c.Agents[i].OnDemand = true, true
			c.Agents[i].Relinking = h.By == plan.BySkein && h.For == plan.RelinkHold
			c.Agents[i] = c.Counted(ctx, c.Agents[i])
		case ok:
			c.Agents[i].Stopped = plan.HeldBy(h) + ": " + again
			// up lifts the hold before it plans, so its dry run
			// counts the agent as the start it will be.
			c.Agents[i].Releases = releases
		}
	}
	return nil
}

// askAsleep asks agent's session to stand down and holds it asleep, with the
// line that says why: one act of ctx's step.
func (c *Crew) askAsleep(ctx context.Context, agent, session, why string) error {
	return step.Act(ctx, func(ctx context.Context) error {
		r, err := c.Stand.Ask(ctx, agent, session, plan.BySkein)
		if err != nil {
			return fmt.Errorf("writing the stand-down request: %w", err)
		}
		if err := c.Stand.Holds().HoldAsleep(ctx, agent, c.Now()); err != nil {
			return fmt.Errorf("holding it off: %w", err)
		}
		c.Stand.Log(ctx, agent, Requested, "asked by "+r.By+": "+why, nil)
		return nil
	})
}

// Sleep is a round's stand-down of an idle agent, one step a round: its
// pane closed where the process has ended, else asked, and closed once it
// has settled.
func (c *Crew) Sleep(ctx context.Context, a plan.Agent, act plan.Action, o plan.Observed) (string, error) {
	if why := c.readFirst(ctx, a, o); why != "" {
		return LeftAsItWas + why, nil
	}
	holds := c.Stand.Holds()
	switch {
	case o.Dead:
		if err := step.Act(ctx, func(ctx context.Context) error {
			if err := c.Launcher.Close(ctx, o.Handle, time.Second); err != nil {
				return err
			}
			c.Stand.Log(ctx, a.Name, Closed, "closed: its process had exited; left off until skein agent start", o.Exit)
			return nil
		}); err != nil {
			return "", fmt.Errorf("closing its pane: %w", err)
		}
		return "closed its pane, left off", nil
	case a.Stopped != "":
		// A stop's close, refused once, tried again now it has settled:
		// a refusal leaves it running and held down, as the stop's
		// own did, and marks the request, so it is tried once more only
		// after it has worked and gone idle again.
		out, err := c.closeAsked(ctx, a)
		switch {
		case err != nil:
			return "", err
		case out.Closed:
			return out.Said() + ", closed, left off", nil
		case out.Code == ending.Code(ending.Refused):
			return "left running: " + out.Why + " (R3)", nil
		}
		return "", errors.New(out.Why)
	case !a.Asleep:
		session := c.Stand.Session(ctx, a, o, c.Stand.Dir(a))
		if session == "" {
			return "", fmt.Errorf("no session id is known for %s, so nothing can be asked of it", a.Name)
		}
		if err := c.askAsleep(ctx, a.Name, session, act.Reason); err != nil {
			return "", err
		}
		return "asked to stand down, left off until a note or a start wakes it", nil
	}
	out, err := c.closeAsked(ctx, a)
	switch {
	case err != nil:
		return "", err
	case out.Closed:
		return out.Said() + ", closed, off until a note or a start", nil
	case out.Code == ending.Code(ending.Refused):
		if err := holds.LetGo(ctx, a.Name); err != nil {
			return "", fmt.Errorf("%s; and letting its off hold go: %w", out.Why, err)
		}
		return "left running: " + out.Why + " (R3)", nil
	}
	return "", errors.New(out.Why)
}

// closeAsked is CloseStopped of a, by the request already written.
func (c *Crew) closeAsked(ctx context.Context, a plan.Agent) (StopOutcome, error) {
	r, err := c.Stand.Asked(a.Name)
	if err != nil {
		return StopOutcome{}, fmt.Errorf("reading its stand-down request: %w", err)
	}
	out := c.CloseStopped(ctx, Stopping{Name: a.Name, Dir: c.Stand.Dir(a), Session: r.Session, PID: c.World.Observed[a.Name].OwnPID, Request: r})
	if out.Unsaved {
		c.Stand.Attn("unsaved: " + out.Why)
	}
	return out, nil
}
