package process

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// copies backs up by saying so: it fails the database bad, and where gate is
// set it says it has begun and waits to be let go on.
type copies struct {
	o           *opened
	bad         string
	begun, gate chan struct{}
}

func (c copies) Copy(_ context.Context, _ io.Closer, folder, name string, _ int) (string, error) {
	if c.gate != nil {
		c.begun <- struct{}{}
		<-c.gate
	}
	c.o.say("copy " + name)
	if name == c.bad {
		return "", errors.New("no room")
	}
	return folder + "/" + name, nil
}

func (copies) Last(string, string) (string, time.Time, error) { return "", time.Time{}, nil }

// backed is a keeper owning each fleet named, its databases opened by o.
func backed(t *testing.T, o *opened, c Copier, names ...string) *Fleets {
	t.Helper()
	f := NewFleets(time.Now)
	f.machine, f.copier = closer{o: o, name: "machine"}, c
	f.open = func(name string) (FleetDatabase, error) { return o.Fleet(t.Context(), name) }
	roster := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if _, err := f.Own(spec.Fleet{Name: n, File: roster}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// A backup copies the machine's database and then each owned fleet's by
// name, and one that fails stops none of the others.
//
// What it costs when this fails: one full disk or broken database, and the
// fleets after it have no backup with nothing saying so.
func TestABackupCopiesEveryDatabaseAndSaysWhichFailed(t *testing.T) {
	t.Parallel()
	o := &opened{}
	got := backed(t, o, copies{o: o, bad: "fleet-acme"}, "tidy", "acme").Backup(t.Context(), "/b", 2)
	want := []spec.DatabaseBackup{{Database: "machine", Path: "/b/machine"}, {Database: "fleet-acme", Error: "no room"}, {Database: "fleet-tidy", Path: "/b/fleet-tidy"}}
	if !slices.Equal(got, want) {
		t.Errorf("Backup: %+v, want %+v", got, want)
	}
}

// While a copy runs, the fleets' rows are still reached, and a let-go
// closes the database only after the copy has ended.
//
// What it costs when this fails: writes stop for as long as a backup takes,
// or a database is closed under its own copy.
func TestALetGoWaitsForABackupAndWritesDoNot(t *testing.T) {
	t.Parallel()
	o := &opened{}
	c := copies{o: o, begun: make(chan struct{}, 2), gate: make(chan struct{})}
	f := backed(t, o, c, "acme")
	done := make(chan []spec.DatabaseBackup, 1)
	go func() { done <- f.Backup(t.Context(), "/b", 1) }()
	<-c.begun
	if _, err := f.Rows(context.Background(), "acme"); err != nil {
		t.Fatalf("a fleet's rows during a backup: %v", err)
	}
	gone := make(chan error, 1)
	go func() { _, err := f.LetGo("acme"); gone <- err }()
	select {
	case err := <-gone:
		t.Fatalf("the let-go ended while the backup still ran: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(c.gate)
	<-done
	if err := <-gone; err != nil {
		t.Fatal(err)
	}
	log := o.said()
	if copied, closed := slices.Index(log, "copy fleet-acme"), slices.Index(log, "close acme"); copied < 0 || closed < copied {
		t.Errorf("the database closed before its copy ended: %v", log)
	}
}

// A fleet taken off the list while a copy runs is let go at the reading
// the copy's end wakes, and the reading itself does not wait for the copy.
//
// What it costs when this fails: a database is closed under its own copy,
// or every fleet's worker goes unread for as long as a backup takes.
func TestAFleetOffTheListIsLetGoAfterABackup(t *testing.T) {
	t.Parallel()
	o := &opened{}
	c := copies{o: o, begun: make(chan struct{}, 2), gate: make(chan struct{})}
	f := backed(t, o, c, "acme")
	none := func() ([]spec.Fleet, error) { return nil, nil }
	quiet := func(string, ...any) {}
	done := make(chan []spec.DatabaseBackup, 1)
	go func() { done <- f.Backup(t.Context(), "/b", 1) }()
	<-c.begun
	woken(f) // the owning's
	f.follow(none, quiet)
	if slices.Contains(o.said(), "close acme") || len(f.Owned()) != 1 {
		t.Errorf("let go under a running backup: %v", o.said())
	}
	if woken(f) {
		t.Error("the reading is woken while the backup still runs")
	}
	close(c.gate)
	<-done
	if !woken(f) {
		t.Error("the backup's end does not wake the reading that lets the fleet go")
	}
	f.follow(none, quiet)
	if !slices.Contains(o.said(), "close acme") || len(f.Owned()) != 0 {
		t.Errorf("not let go after the backup: %v", o.said())
	}
}
