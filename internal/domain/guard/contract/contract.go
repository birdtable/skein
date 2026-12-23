package contract

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Start is what a guard is asked about: one agent about to start or
// resume.
type Start struct {
	Project, Agent string
	// Account is the roster's account for the agent: a pin, auto, or "".
	Account string
	// Acct is the account the start runs on, chosen once for the round
	// (account.Match); PickErr is why none could be, and Acct is then zero.
	Acct    spec.Account
	PickErr error
	Resume  bool
	// Kind and Team are what the share and a kind's max count; an
	// instance's team is its parent's.
	Kind, Team string
	// KindMax is the kind's max, 0 for none (config.Limits).
	KindMax int
	// Model is the agent's model as its config writes it, "" for the
	// runtime's own: the account guard weighs the scoped week it maps to.
	Model string
	// Session is the conversation a resume picks up, and Holders the other
	// live processes whose session records name it (the holder guard).
	// HoldersUnread is why they could not be read.
	Session       string
	Holders       []Held
	HoldersUnread string
	// PastLimit is a person's --past-limit for this command's start: the
	// account guard lets a full account through. It lifts no other
	// guard and no unread reading.
	PastLimit bool
	// Fleet is what runs, as the planner counted it. nil is not counted,
	// and every guard that needs it refuses as unread.
	Fleet *Fleet
}

// A Verdict is one guard's answer. Refused with Unread is a reading that
// could not be taken (it refuses, and says what); refused without it is
// the guard holding the start back on purpose.
type Verdict struct {
	Guard   string `json:"guard"`
	Refused bool   `json:"refused"`
	Unread  bool   `json:"unread,omitempty"`
	// Off is a guard a person turned off, which passes and says so.
	Off bool `json:"off,omitempty"`
	// NotApplicable is a guard with nothing to weigh for this start, which
	// passes and says why: the account guard where no reader is declared
	// (account.go). It is never a reading that failed.
	NotApplicable bool   `json:"not_applicable,omitempty"`
	Reason        string `json:"reason"`
	// Until is when a refusal lifts on its own, where it does: a limit's
	// reset. The agent is queued until then.
	Until *time.Time `json:"until,omitempty"`
	// Bytes is the memory the start is taken to need, which the memory
	// guard sets and the planner reserves for the rest of the round.
	Bytes int64 `json:"bytes,omitempty"`
	// PastLimit is a full account --past-limit let through: the start runs,
	// and its ledger line says so.
	PastLimit bool `json:"past_limit,omitempty"`
	// Level is where a counted limit stands, nil for a guard that counts
	// nothing and for a count not read.
	Level *Level `json:"level,omitempty"`
}

// A Level is a counted limit: how many run, the most that may, and, of the
// machine's places, how many other fleets' floors keep.
type Level struct {
	Used int `json:"used"`
	Max  int `json:"max"`
	Kept int `json:"kept,omitempty"`
}

// At is v with its limit's level: used of most.
func (v Verdict) At(used, most int) Verdict {
	v.Level = &Level{Used: used, Max: most}
	return v
}

// A Held is a process other than the agent's own that holds the session a
// start would resume.
type Held struct {
	PID     int
	Started time.Time
}

// A Fleet is what runs now, as the planner counted it, plus what this round
// has already admitted. A count that could not be taken is in Unread or
// MachineUnread, and the guards that need it refuse.
type Fleet struct {
	// Running is the project's sessions skein holds, instances included.
	Running int
	ByTeam  map[string]int
	ByKind  map[string]int
	// Unread is why the project's sessions could not be counted.
	Unread string
	// Machine is every skein session on the machine, of every project,
	// and MachineBy the same by project.
	Machine       int
	MachineBy     map[string]int
	MachineUnread string
	// Reserved is the memory this round's admitted starts are taken to
	// need, not yet settled (starts in one round subtract each other).
	Reserved int64
}

// Admit counts one more start of s's team and kind in f, and its memory.
func (f *Fleet) Admit(s Start, bytes int64) {
	f.Running++
	f.Machine++
	if f.ByTeam == nil {
		f.ByTeam = map[string]int{}
	}
	if f.ByKind == nil {
		f.ByKind = map[string]int{}
	}
	if f.MachineBy == nil {
		f.MachineBy = map[string]int{}
	}
	if s.Team != "" {
		f.ByTeam[s.Team]++
	}
	f.ByKind[s.Kind]++
	f.MachineBy[s.Project]++
	f.Reserved += bytes
}

// Code is the exit code a command returns for v: 0 when it passed, failed
// for a reading not taken and refused for a guardrail that held
// (kernel/ending).
func (v Verdict) Code() int {
	switch {
	case !v.Refused:
		return 0
	case v.Unread:
		return ending.Code(ending.Failed)
	}
	return ending.Code(ending.Refused)
}

// A Guard is one of the checks on a start.
type Guard interface {
	Name() string
	Check(ctx context.Context, s Start) Verdict
}
