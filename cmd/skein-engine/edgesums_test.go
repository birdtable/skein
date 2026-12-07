//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// doctor --edges reads a week of outside calls the Engine holds through its
// socket, more than one answer could hold as rows: 1,000 calls in the
// machine's database, a tenth of them failed, the spool's lines holding a
// stretch in the middle. Each call
// is counted once, the lines' own and the Engine's sums beyond them, and
// nothing is said unread.
//
// What it costs when this fails: on a machine that has made more calls than
// one answer holds, doctor --edges says skein-engine unread and exits
// failed every time, or counts the calls both hold twice.
func TestDoctorReadsAWeekOfCallsTheEngineHolds(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	getenv := func(k string) string { return env[k] }
	lines := paths.Dirs{State: filepath.Join(home, "lines")}
	now := time.Now().UTC().Truncate(time.Second)
	target := strings.Repeat("a", 1200) // a path's digest and more: a row as long as a call's can be
	call := func(i int) spec.SpoolEvent {
		ts, outcome := now.Add(-6*24*time.Hour+time.Duration(i)*time.Minute), "ok"
		if i%10 == 0 {
			outcome = "failed"
		}
		return spec.SpoolEvent{ID: fmt.Sprintf("e%05d", i), TS: ts, Kind: spec.Kind("git", "fetch"), Src: "edges", Machine: "box",
			Data: map[string]any{"adapter": "git", "op": "fetch", "start": ts.Format(time.RFC3339Nano), "duration_ns": 1, "outcome": outcome, "target": target}}
	}
	const calls = 1000
	var all []spec.SpoolEvent
	for i := range calls {
		all = append(all, call(i))
		if i >= 400 && i < 600 {
			if err := spool.AppendMachine(lines, call(i)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if b, err := json.Marshal(spec.EngineEventRows{Events: all}); err != nil || len(b) <= 1<<20 {
		t.Fatalf("the calls as rows are %d bytes, %v; want more than one answer of 1 MiB holds", len(b), err)
	}
	// put in the machine's database before the engine opens it, as a week
	// of the recorder's batches would leave it
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenMachineWriter(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(w.PutMachineEvents(t.Context(), all), w.Close()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said) }()
	defer func() { cancel(); <-done }()
	limit := time.After(10 * time.Second)
	for !strings.Contains(said.String(), "listening at ") {
		select {
		case <-said.wrote:
		case code := <-done:
			done <- code
			if strings.Contains(said.String(), door.ErrNotHere.Error()) {
				t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
			}
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	c := engineclient.AtSocket(filepath.Join(home, "s", "skein"))
	read, cancelRead := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancelRead()
	sums, unread := doctor.CalledFrom(read, lines, c, now.Add(-doctor.EdgeWindow), now)
	rows := doctor.Edges(nil, doctor.Uses{}, sums)
	if len(unread) != 0 || len(rows) != 1 || rows[0].Calls != calls || rows[0].Failed != calls/10 ||
		rows[0].Last == nil || !rows[0].Last.Equal(call(calls-1).TS) {
		t.Fatalf("doctor's read of %d calls: %+v, unread %q; want them all, each once, %d failed", calls, rows, unread, calls/10)
	}
}
