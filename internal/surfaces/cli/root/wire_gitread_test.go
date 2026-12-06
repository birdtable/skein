package root

// The repository's root is read as the binary reads it, which cmd/skein's
// wire_gitread.go wires and the tree run here in-process does not (#771).

import (
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	cmd.GitRead = gitread.DefaultBranch{}
}
