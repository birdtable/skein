package upkeep

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// held are the databases a test's program holds open.
type held []spec.HeldDatabase

func (h held) Held() []spec.HeldDatabase { return h }

func (h held) WhileOpen(do func([]spec.HeldDatabase)) { do(h) }

// named are held databases with nothing behind them, by name.
func named(names ...string) held {
	var h held
	for _, n := range names {
		h = append(h, spec.HeldDatabase{Name: n})
	}
	return h
}

// machineOf is a program that holds the machine's database, db, alone.
func machineOf(db io.Closer) held { return held{{Name: "machine", DB: db}} }

// fleetOf is a program that holds acme's database, db, alone.
func fleetOf(db io.Closer) held { return held{{Name: "fleet-acme", Fleet: "acme", DB: db}} }

// sweepOnce runs k's sweep for one round over h.
func sweepOnce(t *testing.T, k *Keeper, h held) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	k.Sweep(ctx, h)
}

// chainDB is a fleet's database that keeps the ledger lines appended to it.
type chainDB struct{ lines *[]ledger.Line }

func (chainDB) Close() error { return nil }

func (d chainDB) Head(context.Context, string) (spec.Head, error) {
	if l := *d.lines; len(l) > 0 {
		return spec.Head{Seq: uint64(len(l)), Hash: l[len(l)-1].Hash}, nil
	}
	return spec.Head{}, nil
}

func (d chainDB) Append(_ context.Context, b []byte) (spec.Head, error) {
	var l ledger.Line
	if err := json.Unmarshal(b, &l); err != nil {
		return spec.Head{}, err
	}
	*d.lines = append(*d.lines, l)
	return spec.Head{}, nil
}

// sweptDB is a chained fleet whose sweep answers swept, noting each
// cut-off it is asked for.
type sweptDB struct {
	chainDB
	swept   []spec.Swept
	cutoffs *[]time.Time
}

func (d sweptDB) Sweep(_ context.Context, cutoff time.Time) ([]spec.Swept, error) {
	*d.cutoffs = append(*d.cutoffs, cutoff)
	out := slices.Clone(d.swept)
	for i := range out {
		out[i].Cutoff = cutoff
	}
	return out, nil
}

// sizer measures each database by name, from its table; a name it does not
// hold is an error.
type sizer map[string]int64

func (s sizer) Size(name string) (int64, error) {
	n, ok := s[name]
	if !ok {
		return 0, errors.New("no such file")
	}
	return n, nil
}

// disk is the files of a test's databases: sizer's bytes, files' two parts,
// and copies that keep their names. It fails the database bad.
type disk struct {
	Disk
	sizer
	files  map[string][2]int64
	last   map[string]time.Time
	bad    string
	copied *[]string
}

func (d disk) Size(name string) (int64, error) { return d.sizer.Size(name) }

func (d disk) Files(name string) (file, wal int64, err error) {
	n, ok := d.files[name]
	if !ok {
		return 0, 0, errors.New("no such file")
	}
	return n[0], n[1], nil
}

func (d disk) Copy(_ context.Context, _ io.Closer, folder, name string, _ int) (string, error) {
	if d.copied != nil {
		*d.copied = append(*d.copied, name)
	}
	if name == d.bad || d.bad == "all" {
		return "", errors.New("no room")
	}
	return folder + "/" + name, nil
}

func (d disk) Last(_, name string) (string, time.Time, error) { return "", d.last[name], nil }
