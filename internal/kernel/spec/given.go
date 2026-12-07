package spec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Given is what a Host was last given for one fleet: the copies it reads
// without waiting for the link to whoever gave them. Each row carries At,
// when it was given, and its age is counted from there.
//
// In a put, a nil kind is left as it is, and a kind that is not nil
// replaces all the fleet holds of it, an empty one leaving none. A kind
// read back with no rows says nothing of when, or whether, it was given.
type Given struct {
	Config    []GivenConfig
	Leases    []GivenLease
	Limits    []GivenLimit
	Approvals []GivenApproval
	Scopes    []GivenScope
}

// A GivenConfig is one agent's configuration.
type GivenConfig struct {
	Agent string
	// Version is the id of the configuration version.
	Version string
	// Effective is the effective configuration itself, as JSON.
	Effective json.RawMessage
	At        time.Time
}

// A GivenLease is who holds one scope.
type GivenLease struct {
	ScopeKind, Scope, Agent string
	At                      time.Time
}

// A GivenLimit is one limit, by its own name.
type GivenLimit struct {
	Name   string
	Amount int64
	At     time.Time
}

// A GivenApproval is one decision that approves.
type GivenApproval struct {
	Decision, Outcome string
	// BoundTo is the diff or tree digest it holds for, "" for none.
	BoundTo string
	At      time.Time
}

// A GivenScope is the scope of one work item.
type GivenScope struct {
	Pattern, ExternalID string
	// Scope is the item's scope, as JSON.
	Scope json.RawMessage
	At    time.Time
}

// GivenCopies keeps what a Host was last given.
type GivenCopies interface { //nolint:iface // a port: the engine's store fills it, outside spec
	// PutGiven writes g's kinds for project, all of them or none, as given
	// to the Host on machine: the machine whose ledger chain records it.
	PutGiven(ctx context.Context, project, machine string, g Given) error
	// LastGiven is what project holds, each kind in the order of its key.
	LastGiven(ctx context.Context, project string) (Given, error)
}

// Check is what keeps g from being put for project as given on machine,
// nil when nothing: no project, no machine, a row with no key, no value or
// no time, JSON that does not parse, or a limit below 0.
func (g Given) Check(project, machine string) error {
	var errs []error
	if project == "" {
		errs = append(errs, errors.New("a put names no project"))
	}
	if machine == "" {
		errs = append(errs, errors.New("a put names no machine"))
	}
	bad := func(ok bool, what string, row any) {
		if !ok {
			errs = append(errs, fmt.Errorf("a given %s is not whole: %+v", what, row))
		}
	}
	for _, r := range g.Config {
		bad(r.Agent != "" && r.Version != "" && json.Valid(r.Effective) && !r.At.IsZero(), "configuration", r)
	}
	for _, r := range g.Leases {
		bad(r.ScopeKind != "" && r.Scope != "" && r.Agent != "" && !r.At.IsZero(), "lease", r)
	}
	for _, r := range g.Limits {
		bad(r.Name != "" && r.Amount >= 0 && !r.At.IsZero(), "limit", r)
	}
	for _, r := range g.Approvals {
		bad(r.Decision != "" && r.Outcome != "" && !r.At.IsZero(), "approval", r)
	}
	for _, r := range g.Scopes {
		bad(r.Pattern != "" && r.ExternalID != "" && json.Valid(r.Scope) && !r.At.IsZero(), "scope", r)
	}
	return errors.Join(errs...)
}
