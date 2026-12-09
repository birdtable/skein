package main

// The account guard's port: cswap's files, read through the Accounts port
// and recorded as skein.edge.account.*, for the guard every start asks and
// doctor's account line (#2063).

import (
	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/account/cswap"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// cswapLink is the account adapter's row of the table of edges.
var cswapLink = edges.Link{Adapter: "account/cswap", Direction: "in, local file", Protocol: "file read", //nolint:gochecknoglobals // the adapter's one row, as each wire file's
	R9: "closed for a start when declared and unreadable"}

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	if err := edges.Register(cswapLink); err != nil {
		panic(err)
	}
	account.Wire() // and the switcher as the view reads it
	cmd.AccountsAt = func(dir string, homes func() []spec.ConfigHome) spec.Accounts {
		a, err := edges.WrapAccount(&cswap.Port{Src: cswap.Cswap{Dir: dir}, Homes: homes}, recorder, cswapLink)
		if err != nil {
			return nil // the guard refuses an unwired port as unread (R9)
		}
		return a
	}
}
