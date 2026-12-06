package cswap

// Where the accounts are read from: the Source port, cswap's files behind it
// on a real machine, and a Fake in a test (#795).

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/seam"
)

// A Source is where the accounts are read from: cswap's files on a real
// machine, a Fake in a test. Sources is the registry of them.
type Source interface {
	Name() string
	Read(ctx context.Context) (Report, error)
}

// Sources are the account readers this build knows, by name: cswap at dir.
// A second switcher is one more Add (docs/extending.md).
func Sources(dir string) *seam.Registry[Source] {
	return new(seam.Registry[Source]).MustAdd("cswap", Cswap{Dir: dir})
}

// Cswap reads the switcher's own files at Dir (Read).
type Cswap struct{ Dir string }

// Name is "cswap".
func (Cswap) Name() string { return "cswap" }

// Read is Read(c.Dir). It honours ctx only between files: each is a few KiB.
func (c Cswap) Read(ctx context.Context) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{Dir: c.Dir}, err
	}
	return Read(c.Dir)
}

// Fake is a Source held in memory, for the tests of everything above it.
type Fake struct {
	Report Report
	Err    error
	Calls  int
}

// Name is "fake".
func (*Fake) Name() string { return "fake" }

// Read is f's Report and Err.
func (f *Fake) Read(context.Context) (Report, error) {
	f.Calls++
	return f.Report, f.Err
}
