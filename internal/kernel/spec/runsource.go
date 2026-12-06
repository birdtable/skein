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
