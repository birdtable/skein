package spec

// The names of the guards a start is checked by, which a plan's queued start
// carries as the guard that held it. domain/guard runs them; the Orchestrator
// reads a held start by these names and imports no guard.
const (
	GuardCap     = "cap"
	GuardShare   = "share"
	GuardKind    = "kind"
	GuardPhase   = "phase"
	GuardMachine = "machine"
	GuardMemory  = "memory"
	GuardDisk    = "disk"
	GuardAccount = "account"
	GuardHolder  = "holder"
	GuardSetup   = "setup"
)

// GuardRoom is whether a refusal by the guard called name is the machine or
// the project being full: the head of the queue held there holds everything
// behind it, with no backfill. A refusal by the share, a kind's max, the
// phase or an account is that agent's alone, and the rest go on. A full disk
// is the machine's, so it holds the rest too.
func GuardRoom(name string) bool {
	return name == GuardCap || name == GuardMachine || name == GuardMemory || name == GuardDisk
}

// DefaultPerStart is the flat guess at the memory one new session takes, for
// a kind with no samples.
const DefaultPerStart int64 = 250 << 20
