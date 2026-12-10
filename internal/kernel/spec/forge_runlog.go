package spec

import "errors"

// A RunLogFile is a run log as the forge holds it at one commit: its text,
// the forge's name for that version of the file (GitHub's blob sha), which
// a write over it names, and the commit it was read at. Version is "" where
// the commit holds no such file.
type RunLogFile struct {
	Text, Version, Commit string
}

// A RunLogPut is a run log sent whole to its repo's default branch, the
// forge's one write: Repo is owner/name, Runs the roster's runs folder and
// File a day's log in it, Text the file's new text and Over the Version it
// was read at ("" for a file the branch does not hold yet). Message is the
// commit's, which names the agent the write is for, since the commit is
// made as the machine's forge login.
type RunLogPut struct {
	Repo, Runs, File, Text, Over, Message string
}

// RunLogMost is the largest run log the forge reads or writes, in bytes:
// GitHub's contents API answers a file inline only up to this size. A
// larger one is refused by name, never cut short.
const RunLogMost = 1 << 20

// ErrRunLogMoved is a write the forge refused because the file is no longer
// the Version it was read at: another line landed first, or the file was
// made meanwhile. The writer reads it again and tries again, within its
// bound, and never sends the old text again.
var ErrRunLogMoved = errors.New("the run log moved since it was read")

// ErrRunLogTransient is a read or a write the forge failed in a way that
// passes: an empty or malformed answer, a 5xx, a timeout. The writer tries
// again after a pause, and a line that still meets it is kept, not lost.
var ErrRunLogTransient = errors.New("the forge failed in a way that passes")
