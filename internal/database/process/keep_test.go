package process_test

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// keeping is the upkeep of a test: what its loops were handed, once begun.
type keeping struct {
	swept, copied spec.HeldDatabases
	hold          func() func()
}

// keeper is a Config.Keep that hands what it was given to begun, and runs
// until its context ends.
func keeper(begun chan<- keeping) process.Keep {
	return func(ctx context.Context, swept, copied spec.HeldDatabases, hold func() func()) {
		begun <- keeping{swept: swept, copied: copied, hold: hold}
		<-ctx.Done()
	}
}

// asEngine has this test's process hold the Engine's lock of p until t ends.
func asEngine(t *testing.T, p one) {
	t.Helper()
	path := filepath.Join(p.config.State, spec.EngineLockName)
	l, err := lock.Wait(t.Context(), path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := l.Note("the test's"); err != nil {
		t.Fatal(err)
	}
}

func namesOf(h spec.HeldDatabases) []string {
	var out []string
	for _, d := range h.Held() {
		out = append(out, d.Name+"="+d.Fleet)
	}
	return out
}

// The scheduled upkeep begins once the Engine says it left the machine's
// settings right. It sweeps the open databases the Engine named and backs up
// each open one, for as long as that Engine is connected.
//
// What it costs when this fails: rows are deleted under the settings an
// Engine before this one left, which a person has raised since.
func TestUpkeepWorksOnWhatTheEngineSaidIsRight(t *testing.T) {
	t.Parallel()
	begun := make(chan keeping, 2)
	installed := make(chan bool, 1)
	installed <- false
	p := serve(t, process.Config{Databases: &written{}, Waiting: func() (int, error) { return 0, nil }, Machine: "box", Keep: keeper(begun),
		Installed: func(context.Context, int) (bool, error) {
			select {
			case is := <-installed:
				return is, nil
			default:
				return true, nil
			}
		}})
	for _, name := range []string{"fleet-tidy", "fleet-acme"} {
		if err := p.Open(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	engine := databaseclient.At(p.config.State)
	t.Cleanup(engine.Close)
	if err := engine.Settled(t.Context(), []string{"machine", "fleet-acme"}); err == nil {
		t.Error("a process that does not hold the Engine's lock was believed")
	}
	asEngine(t, p)
	if err := engine.Settled(t.Context(), []string{"machine", "fleet-acme"}); err == nil {
		t.Error("a program that is not the installed skein-engine was believed")
	}
	says := func(names ...string) {
		t.Helper()
		if err := engine.Settled(t.Context(), names); err != nil {
			t.Fatal(err)
		}
	}
	says("fleet-acme")
	select {
	case <-begun:
		t.Fatal("upkeep began with the machine's own settings not right")
	default:
	}

	says("machine", "fleet-acme", "fleet-closed")
	var k keeping
	select {
	case k = <-begun:
	case <-time.After(hang):
		t.Fatal("upkeep never began")
	}
	is := func(when string, swept, copied []string) {
		t.Helper()
		if got := namesOf(k.swept); !slices.Equal(got, swept) {
			t.Errorf("%s it sweeps %q, want %q", when, got, swept)
		}
		if got := namesOf(k.copied); !slices.Equal(got, copied) {
			t.Errorf("%s it backs up %q, want %q", when, got, copied)
		}
	}
	all := []string{"machine=", "fleet-acme=acme", "fleet-tidy=tidy"}
	is("told of acme's settings,", all[:2], all)
	says("machine", "fleet-tidy")
	is("told of tidy's alone,", []string{all[0], all[2]}, all)
	says("fleet-acme")
	is("with the machine's no longer right,", nil, nil)

	says("machine", "fleet-acme")
	is("told again,", all[:2], all)
	engine.Close()
	tick := time.NewTicker(time.Millisecond) // the server sees the close a moment after it
	defer tick.Stop()
	for end := time.After(hang); len(k.copied.Held()) > 0; {
		select {
		case <-tick.C:
		case <-end:
			t.Fatal("the Engine is gone, and its word still holds")
		}
	}
	is("with the Engine gone,", nil, nil)
	if len(begun) > 0 {
		t.Error("upkeep began twice")
	}
}

// closing is a machine's database, which has no ledger, and says when it is
// closed.
type closing chan struct{}

func (l closing) Open(context.Context, string) (io.Closer, error) { return l, nil }

func (l closing) Close() error { close(l); return nil }

// Upkeep under way keeps the program past its rest, and the program ends
// once that is done; ended from outside, it waits for upkeep's own end
// before a database closes.
//
// What it costs when this fails: a sweep or a backup is cut short each time
// the Engine stops during one, or works on a database closed under it.
func TestUpkeepUnderWayKeepsTheProgram(t *testing.T) {
	t.Parallel()
	const rest = 500 * time.Millisecond // the test connects within it
	begun, closed, late := make(chan keeping, 1), make(closing), make(chan bool, 1)
	p := serve(t, process.Config{Databases: closed, Waiting: func() (int, error) { return 0, nil }, Machine: "box", Rest: rest,
		Installed: func(context.Context, int) (bool, error) { return true, nil },
		Keep: func(ctx context.Context, _, _ spec.HeldDatabases, hold func() func()) {
			begun <- keeping{hold: hold}
			<-ctx.Done()
			select {
			case <-closed:
				late <- true
			case <-time.After(100 * time.Millisecond): // long enough for a close that waits for nothing
				late <- false
			}
		}})
	asEngine(t, p)
	engine := databaseclient.At(p.config.State)
	if err := engine.Settled(t.Context(), []string{"machine"}); err != nil {
		t.Fatal(err)
	}
	release := (<-begun).hold()
	engine.Close()
	p.Close()
	p.runsFor(t, 2*rest, "with upkeep under way")
	release()
	p.end(t)
	if <-late {
		t.Error("the database closed before upkeep had ended")
	}
}

// A restore of a fleet's database takes nothing back but the grant's line,
// which the next write leaves in the restored ledger. One of the machine's,
// which holds the settings, stops the scheduled upkeep until the Engine says
// again that they are right.
//
// What it costs when this fails: rows are deleted under settings as old as
// the backup, or a restored ledger does not say who writes to it.
func TestARestoreTakesTheEnginesWordBack(t *testing.T) {
	t.Parallel()
	begun, db := make(chan keeping, 1), &written{}
	p := serve(t, process.Config{Databases: db, Waiting: func() (int, error) { return 0, nil }, Machine: "box", Keep: keeper(begun),
		Installed: func(context.Context, int) (bool, error) { return true, nil },
		Upkeep: func(ctx context.Context, _ string, db spec.OrderedDatabase, _ spec.DatabaseMessage) spec.DatabaseAnswer {
			if err := db.Replace(ctx, func(context.Context) (bool, error) { return true, nil }); err != nil {
				return spec.DatabaseAnswer{Refused: spec.RefusalOf(err)}
			}
			return spec.DatabaseAnswer{}
		}})
	asEngine(t, p)
	client := databaseclient.New(p.To("fleet-acme"), "a run")
	write := func(want int) {
		t.Helper()
		if err := client.DropStart(t.Context(), "acme", "box", "hub"); err != nil {
			t.Fatal(err)
		}
		if _, grants := db.seen(); len(grants) != want {
			t.Errorf("acme's ledger has %d lines of who writes, want %d", len(grants), want)
		}
	}
	restore := func(name string) {
		t.Helper()
		if a, err := p.To(name)(t.Context(), spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: "Restore"}); err != nil || a.Refused != nil {
			t.Fatalf("a restore of %s: %+v, %v", name, a.Refused, err)
		}
	}
	write(1)
	if err := p.Settled(t.Context(), []string{"machine", "fleet-acme"}); err != nil {
		t.Fatal(err)
	}
	k := <-begun
	restore("fleet-acme")
	if got := namesOf(k.swept); !slices.Equal(got, []string{"machine=", "fleet-acme=acme"}) {
		t.Errorf("after a restore of acme's it sweeps %q, want both still", got)
	}
	write(2)
	restore("machine")
	if swept, copied := namesOf(k.swept), namesOf(k.copied); len(swept)+len(copied) != 0 {
		t.Errorf("after a restore of the machine's it sweeps %q and backs up %q, want none before the Engine's word", swept, copied)
	}
}
