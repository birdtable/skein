package spec

import "context"

// A RunSource lists and reads the run logs.
type RunSource interface {
	// Files are the run logs' paths, relative to the repo.
	Files(ctx context.Context) ([]string, error)
	Read(ctx context.Context, file string) ([]byte, error)
	// Where is the repo and branch, as the brief names it.
	Where() string
}

// A RunLogLine is one line for a run log, as the fleet's worker writes it:
// the run repo's clone and the branch it lands on, the runs folder and the
// file in it, the line, and its commit's message.
type RunLogLine struct {
	Clone, Branch, Runs, File, Text, Message string
}
