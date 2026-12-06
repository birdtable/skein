package machine

// The heavy-job slots are the OS reader's package's, in
// internal/adapters/machine. This name forwards to them, so
// internal/jobs takes its slots through the import its layer baseline
// holds, as Read does for the machine.

import osmachine "github.com/birdtable/skein/internal/adapters/machine"

// JobPool is the machine's heavy-job slots and their queue, on go-files' locks.
type JobPool = osmachine.JobPool

// AppendLine adds a line to a file another program made: hatch's budget
// clock, which a slot's wait pauses (#3596).
func AppendLine(path, line string) error { return osmachine.AppendLine(path, line) }
