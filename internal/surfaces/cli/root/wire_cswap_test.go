package root

// The account guard asks cswap's files through the Accounts port, as the
// binary does, which cmd/skein's wire_cswap.go wires and the tree run here
// in-process does not (#2063): unwired, every start and every send's plan
// reads the account as unread and refuses before its dry run.

import (
	"github.com/birdtable/skein/internal/adapters/account/cswap"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	cmd.AccountsAt = func(dir string, homes func() []spec.ConfigHome) spec.Accounts {
		return &cswap.Port{Src: cswap.Cswap{Dir: dir}, Homes: homes}
	}
}
