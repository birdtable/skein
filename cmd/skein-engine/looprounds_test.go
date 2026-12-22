package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's last round is its own newest: another fleet's is not read for
// it, one kept after a later one does not take its place, and a fleet with
// none has none. A loop run again adds to the rounds the one before it left,
// and the Engine lists each loop by its fleet's name, in its own process.
//
// What it costs when this fails: the Engine stops by itself while a start
// waits in a fleet, or never does, since a fleet's round is never read; or
// status gives a fleet another's cost, or none once its loop ran again.
func TestAFleetsLastRoundIsItsOwnNewest(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	now := at
	var l loopRounds
	if r, ok := l.of("acme"); ok {
		t.Errorf("before any round: %+v, want none", r)
	}
	made := func() *engine.Rounds { return &engine.Rounds{Now: func() time.Time { return now }} }
	round := func(r *engine.Rounds, end time.Time, why string) {
		rd := r.Start(why)
		now = end
		rd.End()
	}
	acme := l.measure("acme", made())
	if r, ok := l.of("acme"); ok {
		t.Errorf("a loop with no round ended: %+v, want none", r)
	}
	round(acme, at, "first")
	round(acme, at.Add(time.Minute), "second")
	round(acme, at.Add(time.Second), "left behind")
	round(l.measure("tidy", made()), at.Add(time.Hour), "tidy's")
	if again := l.measure("acme", made()); again != acme {
		t.Error("acme's loop, run again, begins with none of the rounds before it")
	}
	for fleet, want := range map[string]string{"acme": "second", "tidy": "tidy's"} {
		if r, ok := l.of(fleet); !ok || r.Why != want {
			t.Errorf("%s's last round: %+v, %t; want %q", fleet, r, ok, want)
		}
	}
	if r, ok := l.of("other"); ok {
		t.Errorf("a fleet with no round: %+v, want none", r)
	}
	acme.Serve("send").End()
	got := l.loops(7)
	if len(got) != 2 || got[0].Fleet != "acme" || got[1].Fleet != "tidy" {
		t.Fatalf("the loops listed: %+v, want acme's and tidy's", got)
	}
	if a := got[0]; a.Role != spec.ProcessLoop || a.PID != 7 || a.RSS != nil || a.Footprint != nil || len(a.Rounds) != 3 || len(a.Served) != 1 {
		t.Errorf("acme's loop: %+v; want it in process 7 with no memory of its own, 3 rounds and 1 Command", a)
	}
}

// A fleet's rounds outlast a fault of its loop, which runs again and adds to
// them, and go when the fleet is let go; another fleet's stay.
//
// What it costs when this fails: skein engine lists a loop, with its old
// rounds, for a fleet that nobody runs, for as long as the Engine is up; or
// status loses a fleet's cost at each fault.
func TestAFleetLetGoIsNoLongerListedAsALoop(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	fleet := func(name string) spec.Fleet {
		return spec.Fleet{Name: name, File: filepath.Join(dir, name, "skein.toml"), Kept: true}
	}
	var rounds loopRounds
	ran, gone, moved := make(chan string, 8), make(chan struct{}), make(chan struct{})
	var faulted atomic.Bool
	w := inside(workers(paths.Dirs{State: dir}, "skein", nil, func(format string, a ...any) {
		if fmt.Sprintf(format, a...) == "acme's worker is ended" {
			close(gone)
		}
	}), func(ctx context.Context, f spec.Fleet) error {
		rounds.measure(f.Name, &engine.Rounds{Now: time.Now}).Start("a round").End()
		ran <- f.Name
		if f.Name == "acme" && faulted.CompareAndSwap(false, true) {
			return errors.New("a fault")
		}
		<-ctx.Done()
		return nil
	}, func(context.Context) {}, &rounds)
	var list atomic.Pointer[[]spec.Fleet]
	list.Store(&[]spec.Fleet{fleet("acme"), fleet("tidy")})
	w.Fleets, w.Moved, w.Again = func() ([]spec.Fleet, error) { return *list.Load(), nil }, moved, time.Millisecond

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx, w) }()
	t.Cleanup(func() { cancel(); <-done })
	for range 3 { // acme's two and tidy's
		select {
		case <-ran:
		case <-ctx.Done():
			t.Fatal("the loops did not run: acme's twice and tidy's once")
		}
	}
	if got := rounds.loops(7); len(got) != 2 || got[0].Fleet != "acme" || len(got[0].Rounds) != 2 {
		t.Errorf("after acme's fault: %+v, want acme with the rounds of both its loops, and tidy", got)
	}

	list.Store(&[]spec.Fleet{fleet("tidy")})
	select {
	case moved <- struct{}{}:
	case <-ctx.Done():
		t.Fatal("the list was not read again")
	}
	select {
	case <-gone:
	case <-ctx.Done():
		t.Fatal("acme's worker was not ended")
	}
	if got := rounds.loops(7); len(got) != 1 || got[0].Fleet != "tidy" {
		t.Errorf("with acme let go: %+v, want tidy's loop alone", got)
	}
	if r, ok := rounds.of("acme"); ok {
		t.Errorf("with acme let go its last round is %+v, want none", r)
	}
}

// The program with the switch on stops by itself, with code 0, once its
// fleet's loop has made its round and nothing needs it: no agent, no session
// and no caller. Its loop calls its own door for as long as it runs, and is no
// caller whatever the program's file is named: this one's is "binary". What it
// leaves says why it stopped.
//
// What it costs when this fails: with the switch on, the Engine waits for
// ever for a first round that no loop tells it of, or takes its own loop for a
// command that is connected, and never stops by itself.
func TestTheEngineWithItsLoopsInsideStopsByItself(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	folders := foldersIn(t, placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_CONFIG_HOME": filepath.Join(home, "c")}))
	conf, err := machine.ConfigPath(folders)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "skein.toml")
	for path, body := range map[string]string{
		conf: fmt.Sprintf("[engine]\nrest_after = %q\n", machine.MinRestAfter),
		file: noAgents(home),
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	p, err := b.Env(loopsInsideEnv(t, home)...).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}

	r := p.Wait() // nobody asks it anything meanwhile, since a call is a reason to stay
	state := folders.State
	log, _ := os.ReadFile(filepath.Join(state, "acme", watchLog)) // none where no round was made
	if r.Code != 0 || ctx.Err() != nil {
		t.Fatalf("code %d (%v), want its own stop within a minute:\n%s\nacme's log:\n%s", r.Code, ctx.Err(), r.Out(), log)
	}
	if !strings.Contains(string(log), "plan acme") {
		t.Errorf("it stopped with no round of acme's loop made; its log:\n%s", log)
	}
	if s, ran, err := engineclient.TracesAt(state).LastStop(); !ran || err != nil || s.Reason != spec.EngineStopRested {
		t.Errorf("its last stop: %+v, %t, %v; want that it stopped by itself", s, ran, err)
	}
}
