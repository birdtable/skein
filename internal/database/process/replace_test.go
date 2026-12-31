package process

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// files opens a new version of a database each time, 1 the first, noting
// what is done to it.
type files struct {
	mu       sync.Mutex
	opens    int
	did      []string
	fails    error // why it does not open
	unclosed error // why it does not close
}

type version struct {
	of *files
	n  int
}

func (f *files) note(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, what)
}

func (f *files) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.did)
}

func (f *files) Open(context.Context, string) (io.Closer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails != nil {
		return nil, f.fails
	}
	f.opens++
	return version{f, f.opens}, nil
}

func (v version) Close() error { v.of.note("closed"); return v.of.unclosed }

// replacing are f's databases and the order that replaces acme's, whose
// do notes that it ran and mends what kept it from opening.
func replacing(t *testing.T, f *files) (all *databases, replace func() error) {
	t.Helper()
	all = newDatabases(t.Context(), f, func() func() { return func() {} }, func(project string, m []spec.Moved) { f.note(project + " " + m[0].Table + m[0].What) })
	all.replaced = func(name string) { f.note("forgot " + name) }
	return all, func() error {
		o := &ordered{all: all, name: "fleet-acme", gate: all.gate("fleet-acme")}
		defer o.done()
		return o.Replace(t.Context(), func(context.Context) (bool, error) {
			f.note("replaced")
			f.mu.Lock()
			defer f.mu.Unlock()
			f.fails = nil
			return true, nil
		})
	}
}

// call is a call that uses acme's database from now until free.
func call(t *testing.T, all *databases) (n int, free func()) {
	t.Helper()
	return callIn(t.Context(), t, all)
}

// writeCall is call by one that writes.
func writeCall(t *testing.T, all *databases) (n int, free func()) {
	t.Helper()
	return callIn(context.WithValue(t.Context(), writesKey{}, true), t, all)
}

func callIn(ctx context.Context, t *testing.T, all *databases) (n int, free func()) {
	t.Helper()
	u := used{}
	db, err := all.use(context.WithValue(ctx, usedKey{}, u), "fleet-acme")
	if err != nil {
		t.Error(err)
		return 0, func() {}
	}
	return db.(version).n, func() { //nolint:forcetypeassert // files opens nothing else
		for _, f := range u {
			f()
		}
	}
}

// waits fails where f's files were touched by the time everything else in
// the test waits: a restore that waits for nobody has closed one by then.
func waits(t *testing.T, f *files, who string) {
	t.Helper()
	synctest.Wait()
	if did := f.all(); len(did) != 0 {
		t.Fatalf("under %s the restore did %v, want it to wait", who, did)
	}
}

// A restore closes a database only once nobody uses it: an order, the
// scheduled backup or a call.
//
// What it costs when this fails: a backup or an ask reads a file that is
// closed under it, or a write lands in the file the restore puts aside.
func TestARestoreWaitsForWhoeverUsesTheDatabase(t *testing.T) {
	t.Parallel()
	for who, use := range map[string]func(*testing.T, *databases) (free func()){
		"an order": func(t *testing.T, all *databases) func() {
			t.Helper()
			o := &ordered{all: all, name: "fleet-acme", gate: all.gate("fleet-acme")}
			if _, err := o.Open(t.Context()); err != nil {
				t.Fatal(err)
			}
			return o.done
		},
		"the scheduled backup": func(t *testing.T, all *databases) func() {
			t.Helper()
			handed, done := make(chan int), make(chan struct{})
			go all.whileOpen(all.held, func(h []spec.HeldDatabase) { handed <- len(h); <-done })
			if n := <-handed; n != 1 {
				t.Fatalf("it is handed %d databases, want 1", n)
			}
			return func() { close(done) }
		},
		"a call": func(t *testing.T, all *databases) func() {
			t.Helper()
			_, free := call(t, all)
			return free
		},
		"a write": func(t *testing.T, all *databases) func() {
			t.Helper()
			_, free := writeCall(t, all)
			return free
		},
	} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &files{}
				all, replace := replacing(t, f)
				if err := all.open(t.Context(), "fleet-acme"); err != nil {
					t.Fatal(err)
				}
				free := use(t, all)
				restored := make(chan error, 1)
				go func() { restored <- replace() }()
				waits(t, f, who)
				free()
				if err := <-restored; err != nil {
					t.Fatal(err)
				}
				if got, want := f.all(), []string{"closed", "replaced", "forgot fleet-acme", "acme " + spec.MovedReplaced}; !slices.Equal(got, want) {
					t.Errorf("the restore did %q, want %q", got, want)
				}
			})
		})
	}
}

// Asks go on while a restore waits for a backup, and no other backup begins.
// Once the restore waits for the asks, a new one waits too, and is answered
// from the restored database.
//
// What it costs when this fails: the Engine's reads stop for as long as a
// backup runs, or a restore never gets its turn.
func TestAsksGoOnUntilARestoreHasItsTurn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := &files{}
		all, replace := replacing(t, f)
		order := &ordered{all: all, name: "fleet-acme", gate: all.gate("fleet-acme")}
		if _, err := order.Open(t.Context()); err != nil {
			t.Fatal(err)
		}
		restored := make(chan error, 1)
		go func() { restored <- replace() }()
		waits(t, f, "a backup")
		all.whileOpen(all.held, func(h []spec.HeldDatabase) {
			if len(h) != 0 {
				t.Error("a scheduled backup began on a database a restore waits for")
			}
		})
		n, free := call(t, all)
		if n != 1 {
			t.Errorf("an ask while the restore waits is answered from version %d, want 1", n)
		}
		order.done()
		waits(t, f, "an ask")

		later := make(chan int, 1)
		go func() {
			n, free := call(t, all)
			defer free()
			later <- n
		}()
		if synctest.Wait(); len(later) != 0 {
			t.Errorf("an ask that came after the restore was answered from version %d before it", <-later)
		}
		free()
		if err := <-restored; err != nil {
			t.Fatal(err)
		}
		if n := <-later; n != 2 {
			t.Errorf("an ask during the restore is answered from version %d, want the restored one", n)
		}
	})
}

// A write goes on beside a question, an order of upkeep or the scheduled one
// that has not ended, also while a restore waits for it. It is answered while
// the other still has the database.
//
// What it costs when this fails: each guarded tool call of a fleet waits for
// as long as a person's question or a backup runs.
func TestAWriteWaitsForNothingThatRunsLong(t *testing.T) {
	t.Parallel()
	for who, use := range map[string]func(*testing.T, *databases) (free func()){
		"a question": func(t *testing.T, all *databases) func() {
			t.Helper()
			_, free := call(t, all)
			return free
		},
		"an order": func(t *testing.T, all *databases) func() {
			t.Helper()
			o := &ordered{all: all, name: "fleet-acme", gate: all.gate("fleet-acme")}
			if _, err := o.Open(t.Context()); err != nil {
				t.Fatal(err)
			}
			return o.done
		},
		"the scheduled upkeep": func(t *testing.T, all *databases) func() {
			t.Helper()
			handed, done := make(chan int), make(chan struct{})
			go all.whileOpen(all.held, func(h []spec.HeldDatabase) { handed <- len(h); <-done })
			if n := <-handed; n != 1 {
				t.Fatalf("it is handed %d databases, want 1", n)
			}
			return func() { close(done) }
		},
	} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &files{}
				all, replace := replacing(t, f)
				if err := all.open(t.Context(), "fleet-acme"); err != nil {
					t.Fatal(err)
				}
				var late []chan int
				write := func(when string) {
					t.Helper()
					wrote := make(chan int, 1)
					go func() {
						n, free := writeCall(t, all)
						free()
						wrote <- n
					}()
					synctest.Wait()
					select {
					case n := <-wrote:
						if n != 1 {
							t.Errorf("%s a write went to version %d, want 1", when, n)
						}
					default:
						t.Errorf("%s a write waits", when)
						late = append(late, wrote)
					}
				}
				free := use(t, all)
				write("beside " + who)
				restored := make(chan error, 1)
				go func() { restored <- replace() }()
				waits(t, f, who)
				write("while a restore waits for " + who)
				free()
				if err := <-restored; err != nil {
					t.Error(err)
				}
				for _, wrote := range late {
					<-wrote
				}
			})
		})
	}
}

// While a restore waits for the machine's database, which holds the settings,
// a sweep is handed no database, and a backup still each other one.
//
// What it costs when this fails: a sweep asks for settings that are not
// there, and says each fleet is not swept, with nothing wrong.
func TestASweepHasNothingWhileTheMachinesIsToBeRestored(t *testing.T) {
	t.Parallel()
	all, _ := replacing(t, &files{})
	for _, name := range []string{spec.MachineDatabaseName, "fleet-acme"} {
		if err := all.open(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	e := &engine{settled: map[string]bool{spec.MachineDatabaseName: true, "fleet-acme": true}}
	handed := func(backup bool) (names []string) {
		settled{all: all, engine: e, any: backup}.WhileOpen(func(open []spec.HeldDatabase) {
			for _, h := range open {
				names = append(names, h.Name)
			}
		})
		return names
	}
	if got := handed(false); len(got) != 2 {
		t.Fatalf("with no restore a sweep is handed %q, want both", got)
	}
	up := all.gate(spec.MachineDatabaseName).upkeep
	if !up.TryAcquire(everyone) {
		t.Fatal("something still has the machine's database")
	}
	defer up.Release(everyone)
	if got := handed(false); len(got) != 0 {
		t.Errorf("a sweep is handed %q, want none", got)
	}
	if got := handed(true); !slices.Equal(got, []string{"fleet-acme"}) {
		t.Errorf("a backup is handed %q, want acme's alone", got)
	}
}

// A database that does not open is replaced all the same, and then opens.
//
// What it costs when this fails: a person with a damaged file can't restore
// the backup that mends it.
func TestADatabaseThatDoesNotOpenIsReplaced(t *testing.T) {
	t.Parallel()
	f := &files{fails: errors.New("the file is damaged")}
	all, replace := replacing(t, f)
	if err := all.open(t.Context(), "fleet-acme"); err == nil || len(all.broken()) != 1 {
		t.Fatalf("it opens: %v, %v", err, all.broken())
	}
	if err := replace(); err != nil {
		t.Fatal(err)
	}
	if n, free := call(t, all); n != 1 || len(all.broken()) != 0 {
		t.Errorf("once restored it is version %d, and broken are %v", n, all.broken())
	} else {
		free()
	}
}

// A database that does not close is not replaced, and whoever ordered it is
// told so.
//
// What it costs when this fails: the file is moved under a writer that still
// has it open, and what it writes is lost or damages the restored one.
func TestADatabaseThatDoesNotCloseIsNotReplaced(t *testing.T) {
	t.Parallel()
	f := &files{unclosed: spec.ErrNotClosed}
	all, replace := replacing(t, f)
	if err := all.open(t.Context(), "fleet-acme"); err != nil {
		t.Fatal(err)
	}
	if err := replace(); !errors.Is(err, spec.ErrNotClosed) || !strings.Contains(err.Error(), "nothing is restored") {
		t.Errorf("the restore came to %v, want that nothing is restored", err)
	}
	if got := f.all(); !slices.Equal(got, []string{"closed"}) {
		t.Errorf("the restore did %q, want no more than the close", got)
	}
}
