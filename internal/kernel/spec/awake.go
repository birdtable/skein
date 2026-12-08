package spec

// What a session start's hold on the machine's idle sleep (hold_awake) says
// it did, on the start's event: a new hold, or the hold the session's process
// made at its own start, kept (a /clear or a compaction, which keep the
// process). Anything else is why it is unheld.
const (
	AwakeHeld = "held"
	AwakeKept = "kept"
)
