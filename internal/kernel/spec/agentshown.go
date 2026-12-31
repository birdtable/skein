package spec

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// The calls' paths: what a screen shows of a fleet's agents, put, read and
// dropped.
const (
	EngineShowAgentsPath  = "/show-agents"
	EngineAgentsShownPath = "/agents-shown"
	EngineDropShownPath   = "/drop-shown"
)

// EngineShowAgents puts what is shown of agents of the fleet Project, one
// message for all of them.
type EngineShowAgents struct {
	Contract int          `json:"contract"`
	Project  string       `json:"project"`
	Shown    []AgentShown `json:"shown"`
}

// EngineAgentsShownAsk asks what is shown of the agents of the fleet Project.
type EngineAgentsShownAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineAgentsShown answers it, by the agents' names.
type EngineAgentsShown struct {
	Contract int          `json:"contract"`
	Shown    []AgentShown `json:"shown"`
}

// EngineDropShown drops what is shown of Agents, which left the fleet Project.
type EngineDropShown struct {
	Contract int      `json:"contract"`
	Project  string   `json:"project"`
	Agents   []string `json:"agents"`
}

// ShownAgents holds what a screen shows of each agent, as it was last worked
// out: it is there before the first round after a restart.
type ShownAgents interface { //nolint:iface // port: the store implements it, outside this package
	// ShowAgents keeps what each of shown says that differs from what is
	// held, with the time it was written. A value left nil is not told and
	// stays as it is, and so does one that says what is held: nothing is
	// written for it, its time neither. Work told alone of an agent nothing
	// is held of is dropped (With). An agent whose values can't be kept
	// is left out and named in the error, an ErrRefusedRow; the others are
	// kept.
	ShowAgents(ctx context.Context, project string, shown []AgentShown) error
	// AgentsShown is what is held of project's agents, by name. An agent
	// that left the roster keeps its row until it is dropped: a reader takes
	// the roster's.
	AgentsShown(ctx context.Context, project string) ([]AgentShown, error)
	// DropShown drops what is held of each of agents, all of it. One nothing
	// is held of is no error, and an unnamed one is an ErrRefusedRow, with
	// none dropped.
	DropShown(ctx context.Context, project string, agents []string) error
}

// An AgentShown is what a screen shows of one agent. Each value is nil where
// it was not told yet, which is not a reading of nothing (R5). A value's At is
// when it was written, the database's to set.
type AgentShown struct {
	Agent   string        `json:"agent"`
	State   *ShownState   `json:"state,omitempty"`
	Context *ShownContext `json:"context,omitempty"`
	Work    *ShownWork    `json:"work,omitempty"`
	Need    *ShownNeed    `json:"need,omitempty"`
	Pane    *ShownPane    `json:"pane,omitempty"`
}

// A ShownState is what the agent does, in domain/state's words.
type ShownState struct {
	State string `json:"state"`
	Why   string `json:"why,omitempty"`  // why the state is what it is, or was not read
	Note  string `json:"note,omitempty"` // what the runtime adds: what a waiting agent waits on
	Asks  string `json:"asks,omitempty"` // what a permission prompt asks for
	// Source is the runtime's reader that said it.
	Source string `json:"source,omitempty"`
	// Since is when it came to this state, zero where that was not read.
	Since time.Time `json:"since,omitzero"`
	At    time.Time `json:"at,omitzero"`
}

// A ShownContext is how full the agent's context is, in tokens.
type ShownContext struct {
	Used  *int      `json:"used"`            // nil where it was not read
	Limit int       `json:"limit,omitempty"` // 0 where it has none
	Why   string    `json:"why,omitempty"`
	At    time.Time `json:"at,omitzero"`
}

// A ShownWork is what the agent's folder holds that no remote does. At is when
// it was written; in one told, it is when the run it was read in began, zero
// where that is not known, so a row says whether it was read since that run.
type ShownWork struct {
	Dirty    *int      `json:"dirty"`    // files, nil where they were not read
	Unpushed *int      `json:"unpushed"` // commits, nil where they were not read
	Why      string    `json:"why,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

// A ShownNeed is what the agent needs of a person, "" for nothing.
type ShownNeed struct {
	Need string    `json:"need"`
	Why  string    `json:"why,omitempty"`
	At   time.Time `json:"at,omitzero"`
}

// The words a ShownPane says of a pane.
const (
	PaneHeld = "held" // the launcher holds it: its process runs
	PaneGone = "gone" // its process ended, or the launcher holds nothing of it
)

// A ShownPane is what the launcher said of the agent's pane in the run begun
// at Started. A pane gone in a run stays gone in it; one held is as old as the
// last round, which writes nothing where it is held still.
type ShownPane struct {
	Pane    string    `json:"pane,omitempty"` // PaneHeld or PaneGone, "" where it was not read
	Exit    *int      `json:"exit,omitempty"` // nil where the launcher read none
	Why     string    `json:"why,omitempty"`  // why it was not read
	Started time.Time `json:"started,omitzero"`
	At      time.Time `json:"at,omitzero"`
}

// Of is whether p was read in the run begun at started.
func (p *ShownPane) Of(started time.Time) bool {
	return p != nil && !started.IsZero() && p.Started.Equal(shownTime(started))
}

// sound is whether p says held, gone, or why it says neither, and an exit of
// a pane that is gone alone.
func (p ShownPane) sound() bool {
	switch p.Pane {
	case PaneGone:
		return true
	case PaneHeld:
		return p.Exit == nil
	}
	return p.Pane == "" && p.Why != "" && p.Exit == nil
}

// Check is why s can't be kept, nil where it can: it names an agent and a
// state, counts nothing below 0, and says why where it was not read.
func (s AgentShown) Check() error {
	var errs []error
	if s.Agent == "" {
		errs = append(errs, errors.New("it names no agent"))
	}
	if s.State != nil && s.State.State == "" {
		errs = append(errs, errors.New("its state is empty"))
	}
	if c := s.Context; c != nil && (c.Limit < 0 || !counted(c.Used, c.Why)) {
		errs = append(errs, errors.New("its context is below 0, or unread with no reason"))
	}
	if w := s.Work; w != nil && (!counted(w.Dirty, w.Why) || !counted(w.Unpushed, w.Why)) {
		errs = append(errs, errors.New("its unsaved work is below 0, or unread with no reason"))
	}
	if p := s.Pane; p != nil && !p.sound() {
		errs = append(errs, fmt.Errorf("its pane is %q, with an exit or unread with no reason", p.Pane))
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w: what is shown of agent %q: %w", ErrRefusedRow, s.Agent, errors.Join(errs...))
}

// counted is whether n is a count, or unread for the reason why.
func counted(n *int, why string) bool {
	if n == nil {
		return why != ""
	}
	return *n >= 0
}

// With is s with what told says that differs, written at now, and whether
// anything did. Times are held to the millisecond. Unsaved work told alone of
// an agent nothing is held of is a stop's, of one no round shows, so it
// starts no row.
func (s AgentShown) With(told AgentShown, now time.Time) (AgentShown, bool) {
	if s == (AgentShown{}) && told == (AgentShown{Agent: told.Agent, Work: told.Work}) {
		return s, false
	}
	now = shownTime(now)
	s.Agent = told.Agent
	moved := false
	if t := told.State; t != nil {
		next := *t
		next.Since, next.At = shownTime(t.Since), now
		if s.State == nil || !next.same(*s.State) {
			s.State, moved = &next, true
		}
	}
	if t := told.Context; t != nil && (s.Context == nil || !t.same(*s.Context)) {
		next := *t
		next.At = now
		s.Context, moved = &next, true
	}
	if t := told.Work; t != nil && (s.Work == nil || !t.same(*s.Work) || s.Work.At.Before(shownTime(t.At))) {
		next := *t
		next.At = now
		s.Work, moved = &next, true
	}
	if t := told.Need; t != nil && (s.Need == nil || t.Need != s.Need.Need || t.Why != s.Need.Why) {
		next := *t
		next.At = now
		s.Need, moved = &next, true
	}
	if t := told.Pane; t != nil {
		next := *t
		next.Started, next.At = shownTime(t.Started), now
		if s.Pane == nil || !next.same(*s.Pane) {
			s.Pane, moved = &next, true
		}
	}
	return s, moved
}

func (s ShownState) same(o ShownState) bool {
	return s.State == o.State && s.Why == o.Why && s.Note == o.Note && s.Asks == o.Asks && s.Source == o.Source && s.Since.Equal(o.Since)
}

func (c ShownContext) same(o ShownContext) bool {
	return sameCount(c.Used, o.Used) && c.Limit == o.Limit && c.Why == o.Why
}

func (w ShownWork) same(o ShownWork) bool {
	return sameCount(w.Dirty, o.Dirty) && sameCount(w.Unpushed, o.Unpushed) && w.Why == o.Why
}

func (p ShownPane) same(o ShownPane) bool {
	return p.Pane == o.Pane && sameCount(p.Exit, o.Exit) && p.Why == o.Why && p.Started.Equal(o.Started)
}

// sameCount is whether a and b are one count, or both unread.
func sameCount(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// shownTime is t as the database holds it; the zero time stays zero.
func shownTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return t.UTC().Truncate(time.Millisecond)
}
