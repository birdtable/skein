// Package queries holds each question skein's databases are asked by name:
// what it covers and how it is read. It reads through interfaces that have
// no write, so no question changes anything, and it has no transport.
package queries

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The names of the questions.
const (
	Fleets   = spec.QuestionFleets
	Agents   = spec.QuestionAgents
	Agent    = spec.QuestionAgent
	Computer = spec.QuestionComputer
	Needs    = spec.QuestionNeeds
	History  = spec.QuestionHistory
	Usage    = spec.QuestionUsage
)

// ErrUnknownName refuses a question, a fleet or an agent nothing is named.
var ErrUnknownName = spec.ErrUnknownName

// timeLimit is how long one question may read.
const timeLimit = 5 * time.Second

// MachineRows is what the questions read of the machine's database.
type MachineRows interface {
	Projects(ctx context.Context) ([]spec.ProjectEntry, error)
	RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error)
}

// FleetRows is what the questions read of a fleet's database.
type FleetRows interface {
	AgentsShown(ctx context.Context, project string) ([]spec.AgentShown, error)
	Usage(ctx context.Context, q spec.UsageAsk) (spec.FleetUsage, error)
	LedgerPicked(ctx context.Context, machine string, pick spec.LedgerPick, w io.Writer) error
}

// Databases are what the questions are asked of.
type Databases struct {
	Machine MachineRows
	// Fleet gives the database of a fleet the machine lists, open.
	Fleet func(ctx context.Context, name string) (FleetRows, error)
	Host  string // the machine's name
	Now   func() time.Time
}

// Ask is one question.
type Ask = spec.Question

// Answer is what a question read.
type Answer = spec.QuestionAnswer

// A question is one of the named questions.
type question struct {
	name, says string
	read       func(context.Context, Databases, Ask, *Answer) error
}

func questions() []question {
	return []question{
		{Fleets, "every fleet this machine lists, with its agents counted by state", fleetCounts},
		{Agents, "every agent of the fleet that has a row", fleetAgents},
		{Agent, "one agent's row", oneAgent},
		{Computer, "what is held of this computer's room, and the fleets it lists", computer},
		{Needs, "the agents of every fleet whose row says they need a person; a notice is not in it", needs},
		{History, "the fleet's ledger lines of this computer since a time, a day back when none is given", history},
		{Usage, "the fleet's tokens over the last day and week", usage},
	}
}

// Names are the questions' names.
func Names() []string {
	var out []string
	for _, q := range questions() {
		out = append(out, q.name)
	}
	return out
}

// Answered reads a's question from db. A name nothing has is refused with
// ErrUnknownName.
func Answered(ctx context.Context, db Databases, a Ask) (Answer, error) {
	all := questions()
	i := slices.IndexFunc(all, func(q question) bool { return q.name == a.Name })
	if i < 0 {
		return Answer{}, fmt.Errorf("%w: no question %q; there are %v", ErrUnknownName, a.Name, Names())
	}
	ctx, cancel := context.WithTimeout(ctx, timeLimit)
	defer cancel()
	out := Answer{Question: a.Name, AsOf: db.Now().UTC(), Covers: spec.QuestionCovers{Says: all[i].says}}
	if err := all[i].read(ctx, db, a, &out); err != nil {
		return Answer{}, fmt.Errorf("ask %s: %w", a.Name, err)
	}
	return out, nil
}
