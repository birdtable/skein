package proc

// What HoldAwake says it did, on the session start's event: a new hold, or
// the session's hold already there (a resume, a /clear or a compaction).
const (
	AwakeHeld = "held"
	AwakeKept = "kept"
)
