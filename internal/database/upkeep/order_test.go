package upkeep

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// opening is what comes of opening a database: it, or why it does not open.
type opening struct {
	db  io.Closer
	err error
}

// ordering is a database as an order has it: what comes of opening it, the
// times it was opened and replaced, and why it does not open once replaced.
type ordering struct {
	opening
	opens, replaced int
	after           error
}

func (o *ordering) Open(context.Context) (io.Closer, error) { o.opens++; return o.db, o.err }

func (o *ordering) Replace(ctx context.Context, do func(context.Context) (bool, error)) error {
	done, err := do(ctx)
	if done {
		o.replaced++
		err = errors.Join(err, o.after)
	}
	return err
}

// ordered is what k answers the order what for name with args, and how many
// times it opened the database, which comes to o.
func ordered(t *testing.T, k *Keeper, name, what string, o opening, args ...any) (spec.DatabaseAnswer, int) {
	t.Helper()
	on := &ordering{opening: o}
	return k.Order(t.Context(), name, on, message(t, what, args...)), on.opens
}

// message is the order what with args.
func message(t *testing.T, what string, args ...any) spec.DatabaseMessage {
	t.Helper()
	m := spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: what}
	for _, v := range args {
		raw, err := spec.WriteDatabaseValue(v)
		if err != nil {
			t.Fatal(err)
		}
		m.Args = append(m.Args, raw)
	}
	return m
}

// resultOf is a's one result as a T.
func resultOf[T any](t *testing.T, a spec.DatabaseAnswer) T {
	t.Helper()
	var out T
	if a.Refused != nil || len(a.Results) != 1 {
		t.Fatalf("it answered %+v, refused %v, want one result", a.Results, a.Refused)
	}
	if err := spec.ReadDatabaseValue(a.Results[0], &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A backup ordered of one database is of that one, and what its folder holds
// is answered without opening the database.
//
// What it costs when this fails: a person whose database does not open can't
// be told which backup to restore.
func TestABackupIsOrderedOfOneDatabaseAndTheLastIsToldWithoutOpeningIt(t *testing.T) {
	t.Parallel()
	k := &Keeper{Disk: disk{bad: "fleet-acme"}}
	a, opens := ordered(t, k, "fleet-tidy", "Backup", opening{db: closing{}}, "/b", 2)
	if got, want := resultOf[spec.DatabaseBackup](t, a), (spec.DatabaseBackup{Database: "fleet-tidy", Path: "/b/fleet-tidy"}); got != want || opens != 1 {
		t.Errorf("Backup: %+v after %d opens, want %+v after one", got, opens, want)
	}
	a, _ = ordered(t, k, "fleet-acme", "Backup", opening{db: closing{}}, "/b", 2)
	if got := resultOf[spec.DatabaseBackup](t, a); got.Error != "no room" || got.Path != "" {
		t.Errorf("a backup that failed: %+v, want its reason", got)
	}
	broken := errors.New("the file is damaged")
	a, opens = ordered(t, k, "fleet-tidy", "LastBackup", opening{err: broken}, "/b")
	if got := resultOf[spec.DatabaseBackup](t, a); got.Database != "fleet-tidy" || got.Error != "" || opens != 0 {
		t.Errorf("LastBackup: %+v after %d opens, want fleet-tidy's after none", got, opens)
	}
	if a, _ = ordered(t, k, "fleet-tidy", "Backup", opening{err: broken}, "/b", 2); a.Refused == nil || !strings.Contains(a.Refused.Text, "damaged") {
		t.Errorf("a backup of a database that does not open came to %+v, want it refused with why", a)
	}
}

// A build with no database in it refuses to name the newest backup.
//
// What it costs when this fails: a script reads an answer with no path in it
// as a database that was never backed up.
func TestTheNewestBackupIsRefusedByABuildWithNoDatabase(t *testing.T) {
	t.Parallel()
	a, opens := ordered(t, &Keeper{}, "fleet-acme", "LastBackup", opening{}, "/b")
	if a.Refused == nil || !strings.Contains(a.Refused.Text, "no database in it") || len(a.Results) != 0 || opens != 0 {
		t.Errorf("it answered %+v after %d opens, want it refused with why", a, opens)
	}
}

// closing is a database with nothing to it.
type closing struct{}

func (closing) Close() error { return nil }

// A compaction ordered says what it did, or why it did not run, to whoever
// ordered it, and a fleet's ledger says it too.
//
// What it costs when this fails: a person who orders a compaction that does
// not run is told it did, and their file stays as big as it was.
func TestACompactionOrderedSaysWhatItDid(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, database string
		got            spec.Compacted
		err            error
		lines          int
	}{
		{"it ran", "fleet-acme", spec.Compacted{Before: 400, After: 100, Blocks: 8, Free: 6}, nil, 1},
		{"it did not run", "fleet-acme", spec.Compacted{Skipped: "1 of its 8 blocks are free, under 25%"}, nil, 1},
		{"it failed", "fleet-acme", spec.Compacted{}, errors.New("no room"), 1},
		{"the machine's", "machine", spec.Compacted{Before: 400, After: 100}, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var lines []ledger.Line
			asked := 0
			db := compactDB{lines: &lines, got: tc.got, err: tc.err, asked: &asked}
			a, _ := ordered(t, &Keeper{Host: "box", By: spec.DatabaseProgram}, tc.database, "Compact", opening{db: db})
			if tc.err != nil {
				if a.Refused == nil || a.Refused.Text != tc.err.Error() {
					t.Errorf("it answered %+v, want it refused with %v", a, tc.err)
				}
			} else if got := resultOf[spec.Compacted](t, a); got != tc.got {
				t.Errorf("it answered %+v, want %+v", got, tc.got)
			}
			if asked != 1 || len(lines) != tc.lines {
				t.Errorf("compacted %d times with the ledger lines %+v, want once and %d", asked, lines, tc.lines)
			}
			if len(lines) == 1 && (lines[0].Project != "acme" || lines[0].By != spec.DatabaseProgram) {
				t.Errorf("the ledger's line is of %q by %q, want acme by the program that compacted it", lines[0].Project, lines[0].By)
			}
		})
	}
}

// An order whose arguments don't fit, or that is not built, is refused and
// opens nothing.
//
// What it costs when this fails: a backup lands in a folder nobody named, or
// an order nothing carried out reads as done.
func TestAnOrderThatDoesNotFitOpensNothing(t *testing.T) {
	t.Parallel()
	k := &Keeper{Disk: disk{}}
	for _, tc := range []struct {
		what string
		args []any
	}{
		{"Backup", nil}, {"Backup", []any{"/b"}}, {"Backup", []any{"/b", 0}}, {"Backup", []any{"b", 1}}, {"Backup", []any{"/b/../c", 1}},
		{"Backup", []any{1, 1}}, {"LastBackup", []any{"b"}}, {"LastBackup", nil}, {"Compact", []any{1}},
		{"Check", []any{1}}, {"Export", nil}, {"Export", []any{"first"}}, {"Restore", nil}, {"Restore", []any{"machine-1"}}, {"StepBack", nil}, {"StepBack", []any{4}}, {"StepBack", []any{"v0.0.1"}}, {"Stop", nil}, {"Upgrade", nil}, {"", nil},
	} {
		if a, opens := ordered(t, k, "machine", tc.what, opening{db: closing{}}, tc.args...); a.Refused == nil || opens != 0 {
			t.Errorf("%s%v came to %+v after %d opens, want it refused and none", tc.what, tc.args, a, opens)
		}
	}
}

// restoring is a disk whose restore keeps the replaced file at kept, or fails.
type restoring struct {
	Disk
	kept string
	err  error
	of   *string
}

func (r restoring) Restore(_ context.Context, fleet, backup string) (string, error) {
	*r.of = fleet + " from " + backup
	return r.kept, r.err
}

// A restore ordered opens no database, says where the replaced one is kept,
// and where it is not whole says how far it came.
//
// What it costs when this fails: a person whose restored database does not
// open is told nothing was restored, and can't find the file it replaced.
func TestARestoreOrderedSaysWhereTheReplacedOneIsKept(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, database string
		disk           restoring
		after          error
		of             string
		replaced, said int
		refused        []string
	}{
		{"a fleet's", "fleet-acme", restoring{kept: "/s/old"}, nil, "acme from /b/one", 1, 0, nil},
		{"the machine's", "machine", restoring{kept: "/s/old"}, nil, " from /b/one", 1, 1, nil},
		{"where there was none", "fleet-acme", restoring{}, nil, "acme from /b/one", 1, 0, nil},
		{"it failed", "fleet-acme", restoring{err: errors.New("no such backup")}, nil, "acme from /b/one", 0, 0, []string{"no such backup"}},
		{"its line failed", "fleet-acme", restoring{kept: "/s/old", err: errors.New("no line")}, nil, "acme from /b/one", 1, 0, []string{"no line"}},
		{"it does not open", "fleet-acme", restoring{kept: "/s/old"}, errors.New("damaged"), "acme from /b/one", 1, 0, []string{"restored", "/s/old", "damaged"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var of string
			said := 0
			tc.disk.of = &of
			k := &Keeper{Disk: tc.disk, Say: func(string, ...any) { said++ }}
			on := &ordering{after: tc.after}
			a := k.Order(t.Context(), tc.database, on, message(t, "Restore", "/b/one"))
			if of != tc.of || on.opens != 0 || on.replaced != tc.replaced || said != tc.said {
				t.Errorf("it restored %q after %d opens, replaced %d and said %d, want %q, none, %d and %d", of, on.opens, on.replaced, said, tc.of, tc.replaced, tc.said)
			}
			if tc.refused == nil {
				if got := resultOf[string](t, a); got != tc.disk.kept {
					t.Errorf("it says the replaced one is at %q, want %q", got, tc.disk.kept)
				}
				return
			}
			for _, want := range tc.refused {
				if a.Refused == nil || !strings.Contains(a.Refused.Text, want) {
					t.Errorf("it answered %+v, want it refused with %q", a.Refused, want)
				}
			}
		})
	}
}

// back is a database that is set back, to the versions in to.
type back struct {
	closing
	to  *[]int
	err error
}

func (b back) StepBack(_ context.Context, version int) error {
	*b.to = append(*b.to, version)
	return b.err
}

// An order to set a database back takes the release a person goes back to and
// sets it to that release's own version, the machine's or a fleet's.
//
// What it costs when this fails: a fleet's database is left at the machine's
// version, and the older Engine refuses it or steps it again over its rows.
func TestADatabaseIsSetBackToItsReleasesOwnVersion(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{spec.MachineDatabaseName: 4, "fleet-acme": 3} {
		var to []int
		a, _ := ordered(t, &Keeper{}, name, "StepBack", opening{db: back{to: &to}}, "v0.7.0")
		if got := resultOf[int](t, a); got != want || len(to) != 1 || to[0] != want {
			t.Errorf("%s: set to %v and answered %d, want %d", name, to, got, want)
		}
		for why, o := range map[string]opening{
			"no room":       {db: back{to: &to, err: errors.New("no room")}},
			"not set back":  {db: closing{}},
			"it is damaged": {err: errors.New("it is damaged")},
		} {
			if a, _ := ordered(t, &Keeper{}, name, "StepBack", o, "v0.7.0"); a.Refused == nil || !strings.Contains(a.Refused.Text, why) || len(a.Results) != 0 {
				t.Errorf("%s: it answered %+v, want it refused with %q", name, a, why)
			}
		}
	}
}
