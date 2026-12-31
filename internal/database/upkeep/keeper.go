package upkeep

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Keeper keeps the databases a program holds open in shape: it ages their
// detail out, holds each file to its size limit, compacts what a sweep freed
// and measures what each takes. The program hands it the open databases at
// each round, and answers for closing none under it.
type Keeper struct {
	// Sizes measures a database's file; nil holds no size limit and measures
	// nothing.
	Sizes Sizer
	// Host is this machine's name on the ledger's chains and the sizes' rows.
	Host string
	// Rule is how long a fleet's database, or the machine's for "", keeps its
	// detail, read again each Tick (a minute when 0), so a change takes no
	// restart. nil sweeps nothing.
	Rule func(fleet string) (spec.SweepRule, error)
	Tick time.Duration
	// Compact is when a database whose sweep deleted rows is compacted.
	Compact spec.CompactRule
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Say, when not nil, is told what a sweep, a compaction or a measure
	// could not do.
	Say func(format string, a ...any)

	tidying atomic.Bool
}

// A Sizer measures the bytes a database takes on disk, by the name a backup
// gives it: "machine" or "fleet-<name>".
type Sizer interface {
	Size(name string) (int64, error)
}

// Tidying is whether a sweep runs now, a compaction among its work.
func (k *Keeper) Tidying() bool { return k.tidying.Load() }

func (k *Keeper) now() time.Time {
	if k.Now == nil {
		return time.Now()
	}
	return k.Now()
}

func (k *Keeper) say(format string, a ...any) {
	if k.Say != nil {
		k.Say(format, a...)
	}
}

// chain is a database that keeps a ledger, as each fleet's does.
type chain interface {
	Head(ctx context.Context, machine string) (spec.Head, error)
	Append(ctx context.Context, line []byte) (spec.Head, error)
}

// tell adds to db's ledger the line that line makes after this machine's last.
func (k *Keeper) tell(ctx context.Context, db io.Closer, line func(spec.Head) ([]byte, error)) error {
	c, ok := db.(chain)
	if !ok {
		return errors.New("this database keeps no ledger")
	}
	head, err := c.Head(ctx, k.Host)
	if err != nil {
		return err
	}
	b, err := line(head)
	if err != nil {
		return err
	}
	_, err = c.Append(ctx, b)
	return err
}
