package ledger

// An Index handed from one process to another: the Engine's worker keeps
// its index with the world it keeps, and a command in a process of its
// own, whose index has read nothing, starts from it. Each GET of the whole
// chain was a walk of the fleet's history in skein-engine, a fresh
// process's first and its next while its replay ran, so a send's and an
// up's cost grew with every day the fleet kept. The state names the line it
// stands at, by seq and hash, so the first read past it finds that line
// again or reads the chain whole as before: a state of another chain, or
// of one rewritten since, answers nothing.

import (
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// IndexState is an Index as one process hands it to another: where it
// stands in the chain and each agent's folds there.
type IndexState struct {
	At     IndexAt               `json:"at"`
	Agents map[string]AgentFolds `json:"agents"`
}

// IndexAt is the line an IndexState stands at: how many lines it read, and
// the last of them, by what tells one chain's line from another's.
type IndexAt struct {
	N     int       `json:"n"`
	Seq   int64     `json:"seq"`
	Hash  string    `json:"hash"`
	When  time.Time `json:"when"`
	Act   string    `json:"act"`
	Agent string    `json:"agent"`
}

// AgentFolds is one agent's folds, each field the walk of read.go it
// stands for, as an IndexState carries them.
type AgentFolds struct {
	Closed     bool        `json:"closed,omitempty"`      // ClosedSince
	LastRan    time.Time   `json:"last_ran,omitzero"`     // LastRan
	Unended    []time.Time `json:"unended,omitempty"`     // Unended
	Remote     RemoteLinks `json:"remote,omitzero"`       // RemoteLinksOf
	Asked      bool        `json:"asked,omitempty"`       // Ending, before its last word
	Finished   bool        `json:"finished,omitempty"`    // and its last word
	Fresh      bool        `json:"fresh,omitempty"`       // FreshAsked
	Account    string      `json:"account,omitempty"`     // AccountAsked
	Queued     bool        `json:"queued,omitempty"`      // QueuedSince: whether it waits,
	QueuedAt   time.Time   `json:"queued_at,omitzero"`    // and since when
	Ran        spec.Tri    `json:"ran"`                   // Ended
	Clean      spec.Tri    `json:"clean"`                 // Ended
	LastStart  time.Time   `json:"last_start,omitzero"`   // statusread's LastStart
	Reason     string      `json:"reason,omitempty"`      // the reason of its last queued, refused or blocked line, a refusal's marked,
	HasReason  bool        `json:"has_reason,omitempty"`  // since its last start or resume (Apply's deps)
	Holding    bool        `json:"holding,omitempty"`     // Holding: whether a hold stands,
	HoldReason string      `json:"hold_reason,omitempty"` // and its last queue line's reason
	JobEnded   time.Time   `json:"job_ended,omitzero"`    // JobEnded
}

// State is x as another process starts from it, and whether it has one: an
// index that has read no line, or replays a chain, has none.
func (x *Index) State() (IndexState, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.at.n == 0 || x.replaying {
		return IndexState{}, false
	}
	s := IndexState{At: IndexAt{N: x.at.n, Seq: x.at.seq, Hash: x.at.hash, When: x.at.when, Act: x.at.act, Agent: x.at.who},
		Agents: make(map[string]AgentFolds, len(x.agents))}
	for a, f := range x.agents {
		g := AgentFolds(*f)
		g.Unended = slices.Clone(f.Unended)
		s.Agents[a] = g
	}
	return s, true
}

// ReadNone is whether x has read no line and replays none: an index a
// state may start.
func (x *Index) ReadNone() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.at.n == 0 && !x.replaying
}

// Seed starts x from s, another process's index, where x has read no line
// and replays none, and says whether it did: an index that has read lines
// keeps its own, and a state that stands at no line is none. The next read
// asks only past s's line, and finds it again or reads the chain whole
// (TakeNow).
func (x *Index) Seed(s IndexState) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.at.n > 0 || x.replaying || s.At.N <= 0 {
		return false
	}
	agents := make(map[string]*folds, len(s.Agents))
	for a, f := range s.Agents {
		g := folds(f)
		g.Unended = slices.Clone(f.Unended)
		agents[a] = &g
	}
	x.agents = agents
	x.at = at{n: s.At.N, seq: s.At.Seq, hash: s.At.Hash, when: s.At.When, act: s.At.Act, who: s.At.Agent}
	return true
}

// Forget drops this process's index of project's ledger under d, so the
// next read starts as a new process's does: with none, or the state it is
// handed. A test whose worker and command share one process forgets
// between them.
func Forget(d paths.Dirs, project string) { indexes.Delete([2]string{d.State, project}) }
