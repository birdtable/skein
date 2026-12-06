// Package logins is what a roster needs of the machine's logins, each as
// one finding that doctor prints and the plan blocks a start with: doctor
// complains, the start refuses, and nobody is asked for a step. This is the
// finding's shape and the roster it reads; app/doctor reads the git login
// and the runtime's login into findings. Each reading is handed in, the
// adapter's that cmd/skein wires or a test's.
package logins

import (
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Finding is one access a roster needs and the machine lacks, as doctor
// --json reports it: what is missing, where it is set, the agents it holds
// back, and the line doctor and the plan print.
type Finding struct {
	Check   string   `json:"check"`
	Of      string   `json:"of"`
	Missing string   `json:"missing"`
	Where   string   `json:"where,omitempty"`
	Fix     string   `json:"fix"`
	Blocks  []string `json:"blocks"`
	Line    string   `json:"line"`
	// BlocksLine says whom it holds back, every agent where it is all.
	BlocksLine string `json:"blocks_line"`
	// Unread is a finding that could not be read. Either kind blocks the
	// starts it names, and makes doctor end not ready.
	Unread bool `json:"unread,omitempty"`
}

// A Roster is what the findings read of one: its project, and each agent
// with the repo it works in, "" for none.
type Roster struct {
	Project string
	Agents  []Agent
}

// An Agent is one agent of a Roster.
type Agent struct{ Name, Repo string }

// Of is a's finding, holding back blocks of f's agents, and false where a
// is usable.
func Of(f Roster, a access.Access, blocks []string) (Finding, bool) {
	fd, missing := words.Of(a)
	if !missing {
		return Finding{}, false
	}
	fd.Blocks = blocks
	return Finding{Check: fd.Check, Of: fd.Of, Missing: fd.Missing, Where: fd.Where, Fix: fd.Fix, Blocks: fd.Blocks,
		Line: fd.Line(), BlocksLine: fd.BlocksLine(f.Project, len(f.Agents)), Unread: a.Got == spec.Unread}, true
}

// A Home is a config home as the runtime login reads it: its label, its
// folder, and whether it is the default.
type Home struct {
	Label, Dir string
	Default    bool
}

// A Login is the runtime login's reading of a config home.
type Login func(label, dir string, def bool) access.Access
