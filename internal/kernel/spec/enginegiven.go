package spec

import (
	"encoding/json"
	"time"
)

// EngineGivenPath is where skein-engine's socket takes and gives what a
// Host was last given for a fleet: POST puts an EngineGiven, and GET with
// the query fleet answers one.
const EngineGivenPath = "/given"

// EngineGiven is what a Host was last given for Project, as the socket
// carries it, each kind as Given's. In a put, a null kind is left as it is
// and a list, an empty one too, replaces what the fleet holds of it. In an
// answer, a kind the fleet holds no row of is null: unread, which says
// nothing of when, or whether, it was given. Machine is a put's, the
// machine whose Host was given it; an answer names none.
type EngineGiven struct {
	Contract  int                   `json:"contract"`
	Project   string                `json:"project"`
	Machine   string                `json:"machine,omitempty"`
	Config    []EngineGivenConfig   `json:"config"`
	Leases    []EngineGivenLease    `json:"leases"`
	Limits    []EngineGivenLimit    `json:"limits"`
	Approvals []EngineGivenApproval `json:"approvals"`
	Scopes    []EngineGivenScope    `json:"scopes"`
}

// EngineGivenConfig is a GivenConfig on the socket.
type EngineGivenConfig struct {
	Agent     string          `json:"agent"`
	Version   string          `json:"version"`
	Effective json.RawMessage `json:"effective"`
	At        time.Time       `json:"at"`
}

// EngineGivenLease is a GivenLease on the socket.
type EngineGivenLease struct {
	ScopeKind string    `json:"scope_kind"`
	Scope     string    `json:"scope"`
	Agent     string    `json:"agent"`
	At        time.Time `json:"at"`
}

// EngineGivenLimit is a GivenLimit on the socket.
type EngineGivenLimit struct {
	Name   string    `json:"name"`
	Amount int64     `json:"amount"`
	At     time.Time `json:"at"`
}

// EngineGivenApproval is a GivenApproval on the socket.
type EngineGivenApproval struct {
	Decision string    `json:"decision"`
	Outcome  string    `json:"outcome"`
	BoundTo  string    `json:"bound_to,omitempty"`
	At       time.Time `json:"at"`
}

// EngineGivenScope is a GivenScope on the socket.
type EngineGivenScope struct {
	Pattern    string          `json:"pattern"`
	ExternalID string          `json:"external_id"`
	Scope      json.RawMessage `json:"scope"`
	At         time.Time       `json:"at"`
}

// Given is m's kinds as Given's, a null kind nil and an empty one empty.
func (m EngineGiven) Given() Given {
	return Given{
		Config:    rowsOf(m.Config, func(r EngineGivenConfig) GivenConfig { return GivenConfig(r) }),
		Leases:    rowsOf(m.Leases, func(r EngineGivenLease) GivenLease { return GivenLease(r) }),
		Limits:    rowsOf(m.Limits, func(r EngineGivenLimit) GivenLimit { return GivenLimit(r) }),
		Approvals: rowsOf(m.Approvals, func(r EngineGivenApproval) GivenApproval { return GivenApproval(r) }),
		Scopes:    rowsOf(m.Scopes, func(r EngineGivenScope) GivenScope { return GivenScope(r) }),
	}
}

// EngineGivenOf is g for project as the socket carries it, a nil kind null
// and an empty one empty.
func EngineGivenOf(project string, g Given) EngineGiven {
	return EngineGiven{
		Contract: ContractVersion, Project: project,
		Config:    rowsOf(g.Config, func(r GivenConfig) EngineGivenConfig { return EngineGivenConfig(r) }),
		Leases:    rowsOf(g.Leases, func(r GivenLease) EngineGivenLease { return EngineGivenLease(r) }),
		Limits:    rowsOf(g.Limits, func(r GivenLimit) EngineGivenLimit { return EngineGivenLimit(r) }),
		Approvals: rowsOf(g.Approvals, func(r GivenApproval) EngineGivenApproval { return EngineGivenApproval(r) }),
		Scopes:    rowsOf(g.Scopes, func(r GivenScope) EngineGivenScope { return EngineGivenScope(r) }),
	}
}

// Unread is g with each kind of no rows nil: what was read of a fleet,
// where a kind with none says nothing.
func (g Given) Unread() Given {
	return Given{Config: noneNil(g.Config), Leases: noneNil(g.Leases), Limits: noneNil(g.Limits),
		Approvals: noneNil(g.Approvals), Scopes: noneNil(g.Scopes)}
}

// rowsOf is each of rows made by to, nil only when rows is.
func rowsOf[R, S any](rows []R, to func(R) S) []S {
	if rows == nil {
		return nil
	}
	out := make([]S, 0, len(rows))
	for _, r := range rows {
		out = append(out, to(r))
	}
	return out
}

// noneNil is rows, nil where it holds none.
func noneNil[R any](rows []R) []R {
	if len(rows) == 0 {
		return nil
	}
	return rows
}
