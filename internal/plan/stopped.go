package plan

// A stop's hold: stop NAME, stop --team and stop --all write the
// agents they stand down into the fleet's holds table, and the plan
// leaves each one down, so the Engine's rounds do not start again what a
// person just stopped. The next start of the fleet releases them all, and
// start NAME releases one. A round never releases: the Engine runs its worker
// again on its own, and that is not a person asking for the fleet back.
//
// An idle stand-down holds its agent asleep in the same table: the
// watch put it down, so up leaves it down, and start NAME wakes it
// (a note, once notes wake an agent). A person's stop is never woken.
//
// A park holds its agent parked: closed at its prompt with no
// stand-down, so up leaves it down, and start NAME or a note
// resumes its conversation.
//
// A person's stop outranks both: a park or an idle stand-down of an
// agent a stop holds keeps the stop's hold, and only a note an agent or a
// person sent wakes one asleep or parked, never a notice skein filed itself.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// holdsWithin bounds one call to the holds: the fleet's writer commits a
// hold in a moment, so a wait this long is a fault.
var holdsWithin = 10 * time.Second //nolint:gochecknoglobals // a test shortens it

// Holds is a fleet's holds, kept in its database through the Engine.
type Holds struct {
	rows    spec.HoldRows
	project string
	err     error
}

// HoldsAt is the holds of project, through the state folder's Engine. A
// build that wired no holds says so on the first call.
func HoldsAt(state, project string) Holds {
	rows, err := spec.WiredHolds(state)
	return Holds{rows: rows, project: project, err: err}
}

// HoldsIn is the holds of project in rows, for a caller that has them.
func HoldsIn(rows spec.HoldRows, project string) Holds { return Holds{rows: rows, project: project} }

// within runs do, a write, as withinCtx does under ctx, whose end does not
// stop it: a hold says what was done to its agent already. The rows refuse
// one of a step that was left.
func (h Holds) within(ctx context.Context, do func(ctx context.Context, rows spec.HoldRows) error) error {
	return h.withinCtx(context.WithoutCancel(ctx), do)
}

// withinCtx runs do with a context bounded by holdsWithin under parent.
func (h Holds) withinCtx(parent context.Context, do func(ctx context.Context, rows spec.HoldRows) error) error {
	if h.err != nil {
		return h.err
	}
	ctx, cancel := context.WithTimeout(parent, holdsWithin)
	defer cancel()
	return do(ctx, h.rows)
}

// A Stop is who stood an agent down, and when.
type Stop struct {
	// By is who held it: the command a person or an agent ran ("stop",
	// "stop --team core", "stop --all"), the one who ran skein park, or
	// BySkein for a hold skein made on its own.
	By string    `json:"by"`
	At time.Time `json:"at"`
	// Reason is Asleep for an idle stand-down, Parked for a park, "" for a
	// person's stop.
	Reason string `json:"reason,omitempty"`
	// For is why skein held it: IdleTimeout for an idle stand-down, or why
	// a park made room and whom for; "" for a park asked by name.
	For string `json:"for,omitempty"`
}

// BySkein is the By of a hold skein made on its own, which no person asked
// for: an idle stand-down, and a park a round made for room or for notes.
const BySkein = "skein"

// IdleTimeout is the For of an idle stand-down's hold: idle past its
// idle_timeout.
const IdleTimeout = "idle_timeout"

// NotAsked is the For of an asleep hold on an agent nobody asked for: a start
// of another agent brought the fleet to the Engine, whose rounds start every
// agent declared, and this one was not running. It waits as an on-demand one
// does, for its own start or a note, and a start of the whole fleet lifts it.
const NotAsked = "not_asked"

// EngineStop is the For of the park a stop of the Engine made first: nobody
// put that one agent away, so a start of the fleet asks for it back, where a
// park made for anything else stays.
const EngineStop = "engine_stop"

// AskedBack is the For of an EngineStop park once a start of the fleet asked
// for its agent: every round starts it, on demand or not, until a start goes
// through and lets the hold go, so one that waits for its lead or for room
// still comes back.
const AskedBack = "asked_back"

// StoodDownBy begins the For of a fleet's stop's hold on an agent it ended:
// who ran it follows, "" for a person.
const StoodDownBy = "stood_down_by:"

// WasOff, WasAsleep and WasParked are the For of a fleet's stop's hold on an
// agent that was off already: off, stood down idle, or paused, whose time the
// hold keeps.
const (
	WasOff    = "was_off"
	WasAsleep = "was_asleep"
	WasParked = "was_parked"
)

// Asleep is the hold of an agent stood down idle: past its idle_timeout, or
// the longest idle while a start waits on memory.
const Asleep = "asleep"

// Parked is the hold of an agent a park closed at its prompt.
const Parked = "parked"

// Wakes is whether a hold of reason is lifted by a note or a start, and
// left by up: asleep or parked, never a person's stop.
func Wakes(reason string) bool { return reason == Asleep || reason == Parked }

// ReadStopped is the holds, none when there are none.
func (h Holds) ReadStopped() (map[string]Stop, error) {
	return h.ReadStoppedIn(context.Background()) //nolint:forbidigo // the holds' readers take no context
}

// ReadStoppedIn is ReadStopped under ctx.
func (h Holds) ReadStoppedIn(ctx context.Context) (map[string]Stop, error) {
	out := map[string]Stop{}
	err := h.withinCtx(ctx, func(ctx context.Context, rows spec.HoldRows) error {
		held, err := rows.Holds(ctx, h.project)
		for _, x := range held {
			out[x.Agent] = Stop{By: x.By, At: x.At, Reason: x.Reason, For: x.For}
		}
		return err
	})
	if errors.Is(err, spec.ErrEngineNeverRan) {
		return map[string]Stop{}, nil // no engine has run here, so nothing was ever held
	}
	if err != nil {
		return nil, fmt.Errorf("%s's holds: %w", h.project, err)
	}
	return out, nil
}

// PutDown is when each parked or asleep agent was put down, from the times of
// the holds: none when they cannot be read, which leaves a lead's idle dated
// by its own.
func (h Holds) PutDown() map[string]time.Time {
	out := map[string]time.Time{}
	holds, err := h.ReadStopped()
	if err != nil {
		return out
	}
	for name, s := range holds {
		out[name] = s.At
	}
	return out
}

// HoldStopped adds agents to the holds, each by by at now, over any hold
// they have.
func (h Holds) HoldStopped(ctx context.Context, agents []string, by string, now time.Time) error {
	rows := make([]spec.StopHold, 0, len(agents))
	for _, a := range agents {
		rows = append(rows, spec.StopHold{Project: h.project, Agent: a, By: by, At: now.UTC()})
	}
	return h.put(ctx, rows, true)
}

// HoldFleet holds agents down for a fleet's stop, by the command by, which
// who ran ("" for a person), at now. One that off says is off already keeps
// when and why it was: a person's stop of it is left as it is, a hold skein
// or a park made becomes a person's stop that keeps its time and says what it
// was, and one with no hold is said to have been off. The others say who
// stood the fleet down.
func (h Holds) HoldFleet(ctx context.Context, agents []string, off func(string) bool, by, who string, now time.Time) error {
	held, err := h.ReadStoppedIn(ctx)
	if err != nil {
		return err
	}
	rows := make([]spec.StopHold, 0, len(agents))
	for _, a := range agents {
		row := spec.StopHold{Project: h.project, Agent: a, By: by, At: now.UTC(), For: StoodDownBy + who}
		if off(a) {
			old, ok := held[a]
			switch {
			case ok && old.Reason == "":
				continue
			case ok && old.For == NotAsked:
				row.At, row.For = old.At, WasOff
			case ok && old.Reason == Asleep:
				row.At, row.For = old.At, WasAsleep
			case ok && old.Reason == Parked:
				row.At, row.For = old.At, WasParked
			default:
				row.For = WasOff
			}
		}
		rows = append(rows, row)
	}
	return h.put(ctx, rows, true)
}

// HoldAsleep holds agent asleep: stood down by skein at now, idle past its
// idle_timeout, whoever ran the round.
func (h Holds) HoldAsleep(ctx context.Context, agent string, now time.Time) error {
	return h.hold(ctx, agent, Stop{By: BySkein, At: now.UTC(), Reason: Asleep, For: IdleTimeout})
}

// HoldNotAsked leaves agents off as NotAsked, by by, the start of another agent,
// at now. One a hold already keeps down as a person's stop is left as it is.
func (h Holds) HoldNotAsked(ctx context.Context, agents []string, by string, now time.Time) error {
	rows := make([]spec.StopHold, 0, len(agents))
	for _, a := range agents {
		rows = append(rows, spec.StopHold{Project: h.project, Agent: a, By: by, At: now.UTC(), Reason: Asleep, For: NotAsked})
	}
	return h.put(ctx, rows, false)
}

// HoldParked holds agent parked: closed at its prompt, by by at now, for
// whom it made room ("" for none).
func (h Holds) HoldParked(ctx context.Context, agent, by, forWhom string, now time.Time) error {
	return h.hold(ctx, agent, Stop{By: by, At: now.UTC(), Reason: Parked, For: forWhom})
}

// hold writes s for agent, unless a person's stop holds it already: a park or
// an idle stand-down of an agent a person stopped closes it and leaves the
// stop's hold as it was, so no note wakes it. The fleet's writer decides it
// in the transaction that writes.
func (h Holds) hold(ctx context.Context, agent string, s Stop) error {
	return h.put(ctx, []spec.StopHold{{Project: h.project, Agent: agent, By: s.By, At: s.At, Reason: s.Reason, For: s.For}}, false)
}

func (h Holds) put(ctx context.Context, rows []spec.StopHold, overStops bool) error {
	return h.within(ctx, func(ctx context.Context, held spec.HoldRows) error { return held.PutHolds(ctx, rows, overStops) })
}

// fleets is whether a start of the whole fleet lifts s: a person's stop, an
// agent left off since nobody had asked for it, and one an Engine stop parked.
func (s Stop) fleets() bool { return !Wakes(s.Reason) || s.For == NotAsked || s.For == EngineStop }

// AskBack turns the EngineStop parks of agents, every one when nil, into
// AskedBack ones, and returns whose, sorted.
func (h Holds) AskBack(ctx context.Context, agents []string) ([]string, error) {
	holds, err := h.ReadStoppedIn(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	var rows []spec.StopHold
	for a, s := range holds {
		if s.For == EngineStop && (agents == nil || slices.Contains(agents, a)) {
			out = append(out, a)
			rows = append(rows, spec.StopHold{Project: h.project, Agent: a, By: s.By, At: s.At, Reason: s.Reason, For: AskedBack})
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	sort.Strings(out)
	return out, h.put(ctx, rows, false)
}

// Liftable is who of the holds a start of agents would release or ask back,
// sorted: of the whole fleet when nil.
func (h Holds) Liftable(agents []string) ([]string, error) {
	holds, err := h.ReadStopped()
	if err != nil {
		return nil, err
	}
	var out []string
	for a, s := range holds {
		if (agents == nil && s.fleets()) || slices.Contains(agents, a) {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ReleaseStopped takes agents out of the holds, and returns those it
// released, sorted. agents nil is every person's stop and every agent left
// off as NotAsked, and no other agent asleep or parked: a start of the fleet
// asks for the fleet back, and an idle agent stays down until something wakes it.
// The ones an Engine stop parked are AskBack's.
func (h Holds) ReleaseStopped(ctx context.Context, agents []string) (out []string, err error) {
	scope := spec.ReleaseNamed
	if agents == nil {
		scope = spec.ReleasePersons
	}
	err = h.within(ctx, func(ctx context.Context, rows spec.HoldRows) (err error) {
		var off []string
		if agents == nil {
			held, err := rows.Holds(ctx, h.project)
			if err != nil {
				return err
			}
			for _, x := range held {
				if x.For == NotAsked {
					off = append(off, x.Agent)
				}
			}
		}
		if out, err = rows.ReleaseHolds(ctx, h.project, agents, scope); err != nil || len(off) == 0 {
			return err
		}
		more, err := rows.ReleaseHolds(ctx, h.project, off, spec.ReleaseNamed)
		out = append(out, more...)
		sort.Strings(out)
		return err
	})
	return out, err
}

// LetGo takes agent's own asleep or parked hold out: a park or an idle
// stand-down undone, or a note that woke it. A person's stop is left, since
// only start and up release one.
func (h Holds) LetGo(ctx context.Context, agent string) error {
	return h.within(ctx, func(ctx context.Context, rows spec.HoldRows) error {
		_, err := rows.ReleaseHolds(ctx, h.project, []string{agent}, spec.ReleaseWaking)
		return err
	})
}
