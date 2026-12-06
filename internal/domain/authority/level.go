package authority

import "time"

// A Level is a level of autonomy: a [levels.<name>] table's keys, or the
// base level, which no table names and which asks for everything.
type Level struct {
	Name             string
	Base             bool
	Approve, Prove   []string
	IndependentCheck bool
	ReviewBudget     time.Duration
	// Segregate is the level's four-eyes pair, the approving role first and
	// the building role second; nil asks for none (Segregated).
	Segregate []string
}

// EveryProof is the proof list's word for every proof the project runs.
const EveryProof = "*"

// Operator is the approver the base level asks for: a person, never an
// agent.
const Operator = "operator"
