package queries

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// unreadState counts an agent whose row has no state.
const unreadState = "unread"

// FleetCounts is one fleet's agents, counted.
type FleetCounts struct {
	Fleet  string         `json:"fleet"`
	Agents int            `json:"agents"`
	States map[string]int `json:"states"` // by domain/state's word; unread where none was read
	Needs  int            `json:"needs"`  // those that need a person
}

// A Need is one agent that needs a person.
type Need struct {
	Fleet string         `json:"fleet"`
	Agent string         `json:"agent"`
	Need  spec.ShownNeed `json:"need"`
}

// everyFleet hands each listed fleet's rows to read. One that can't be read
// is named in what out covers, and the others are read all the same.
func everyFleet(ctx context.Context, db Databases, out *Answer, read func(name string, rows []spec.AgentShown)) error {
	listed, err := db.Machine.Projects(ctx)
	if err != nil {
		return fmt.Errorf("read the fleets this computer lists: %w", err)
	}
	for _, p := range listed {
		rows, err := shown(ctx, db, p.Name)
		if err != nil {
			out.Covers.Unread = append(out.Covers.Unread, Unread{Fleet: p.Name, Why: err.Error()})
			continue
		}
		out.Covers.Fleets = append(out.Covers.Fleets, p.Name)
		read(p.Name, rows)
	}
	return ctx.Err()
}

func shown(ctx context.Context, db Databases, fleet string) ([]spec.AgentShown, error) {
	rows, err := db.Fleet(ctx, fleet)
	if err != nil {
		return nil, err
	}
	return rows.AgentsShown(ctx, fleet)
}

// listed is the database of the fleet a names, refused where this computer
// lists none of that name.
func listed(ctx context.Context, db Databases, fleet string, out *Answer) (FleetRows, error) {
	all, err := db.Machine.Projects(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fleets this computer lists: %w", err)
	}
	if !slices.ContainsFunc(all, func(p spec.ProjectEntry) bool { return p.Name == fleet }) {
		return nil, fmt.Errorf("%w: this computer lists no fleet %q", ErrUnknownName, fleet)
	}
	out.Covers.Fleets = []string{fleet}
	return db.Fleet(ctx, fleet)
}

func fleetCounts(ctx context.Context, db Databases, _ Ask, out *Answer) error {
	return everyFleet(ctx, db, out, func(name string, rows []spec.AgentShown) {
		c := FleetCounts{Fleet: name, Agents: len(rows), States: map[string]int{}}
		for _, r := range rows {
			word := unreadState
			if r.State != nil && r.State.State != "" {
				word = r.State.State
			}
			c.States[word]++
			if r.Need != nil && r.Need.Need != "" {
				c.Needs++
			}
		}
		out.Fleets = append(out.Fleets, c)
	})
}

func needs(ctx context.Context, db Databases, _ Ask, out *Answer) error {
	return everyFleet(ctx, db, out, func(name string, rows []spec.AgentShown) {
		for _, r := range rows {
			if r.Need != nil && r.Need.Need != "" {
				out.Needs = append(out.Needs, Need{Fleet: name, Agent: r.Agent, Need: *r.Need})
			}
		}
	})
}

func fleetAgents(ctx context.Context, db Databases, a Ask, out *Answer) error {
	rows, err := listed(ctx, db, a.Fleet, out)
	if err != nil {
		return err
	}
	out.Agents, err = rows.AgentsShown(ctx, a.Fleet)
	return err
}

func oneAgent(ctx context.Context, db Databases, a Ask, out *Answer) error {
	if err := fleetAgents(ctx, db, a, out); err != nil {
		return err
	}
	i := slices.IndexFunc(out.Agents, func(r spec.AgentShown) bool { return r.Agent == a.Agent })
	if i < 0 {
		return fmt.Errorf("%w: fleet %q has no row of an agent %q", ErrUnknownName, a.Fleet, a.Agent)
	}
	out.Agents = out.Agents[i : i+1]
	return nil
}
