//go:build cgo

package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/database/store"
	state "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A turn that ends with the engine stopped reads idle once an engine has
// started again: the Stop hook keeps the end unsent, the start takes it
// into the database that holds the turn's start, and what status reads over
// the socket is idle.
//
// What it costs when this fails: an agent that finished while the engine was
// down shows as working until its next prompt.
func TestATurnEndedWithTheEngineStoppedReadsIdleAfterItsStart(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	_, getenv, stop := engineAt(t, home)
	if code := stop(); code != 0 {
		t.Fatalf("the first stop: %d", code)
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	began := unsent.Filled(spec.SpoolEvent{Project: "acme", Agent: "builder-2", Session: "s-1",
		Kind: state.HookTurnStart, Src: "hook", TS: time.Now().Add(-time.Minute)})
	err = db.PutEvent(t.Context(), began, nil)
	if cerr := db.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}

	h := hook.Machine(d)
	var out, said bytes.Buffer
	h.In, h.Out, h.Err = strings.NewReader(`{"session_id":"s-1"}`), &out, &said
	h.Env = hook.Env{Project: "acme", Agent: "builder-2"}
	h.Engine = engineclient.HookAt(d.State)
	if code := hook.Run("claude", hook.EvStop, "", h); code != 0 || out.Len()+said.Len() != 0 {
		t.Fatalf("the stop hook with no engine: %d %q %q, want it to pass in silence", code, out.String(), said.String())
	}
	if n, _, err := unsent.Waiting(d.State); n != 1 || err != nil {
		t.Fatalf("%d files kept by the hook (%v), want the turn's end", n, err)
	}

	_, _, stop = engineAt(t, home)
	// waited for: its lock holds home open
	t.Cleanup(func() {
		if code := stop(); code != 0 {
			t.Errorf("the second stop: %d", code)
		}
	})
	rows := statusread.LastHooks{State: d.State, Reads: func(string) spec.EngineReads {
		return engineclient.AtSocket(d.State)
	}}.For("acme")
	// the take-in runs beside the start: until it is through, the session has
	// an event with no row and none of its rows is read
	var got *state.HookReading
	for limit := time.After(time.Minute); got == nil; {
		read, err := observe.RowHooks(t.Context(), rows, time.Now().Add(-time.Hour), []string{"s-1"})
		if err != nil {
			t.Fatal(err)
		}
		if got = read["s-1"]; got == nil {
			select {
			case <-limit:
				t.Fatal("no row of the session was read within a minute of the start")
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	if says, ok := state.HookSays(got, spec.Yes); !ok || says.State != state.Idle {
		t.Errorf("the session reads %q from its %s, want idle", says.State, got.Kind)
	}
}
