package main

import (
	"context"
	"path/filepath"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/account/cswap"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// accountReads is process.Config's Accounts: the account switcher of the
// environment ctx carries, its files watched by n.
func accountReads(ctx context.Context, n notices) process.SwitcherReads {
	dir := func() (string, error) {
		e, err := environ.From(ctx)
		if err != nil {
			return "", err
		}
		return cswap.Dir(e)
	}
	return process.SwitcherReads{
		MaxAge: guard.MaxAge,
		Read: func() (spec.SwitcherSight, error) {
			d, err := dir()
			if err != nil {
				return spec.SwitcherSight{}, err
			}
			return account.Sight(d)
		},
		Moved: func() <-chan struct{} {
			// one not there is looked at within a minute
			if d, err := dir(); err == nil {
				for _, path := range []string{filepath.Join(d, "cache"), filepath.Join(d, "sequence.json")} {
					_ = n.Watch(path) //nolint:errcheck // not there yet
				}
			}
			return n.Moved()
		},
	}
}
