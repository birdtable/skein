package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Engine of another door names its number in the refusal a read of its
// fleets ends in, and a client that speaks that number reads its fleets,
// hands it a stop and reads what it did; every message it is sent carries
// its own number. An older release's and a newer one's alike.
//
// What it costs when this fails: after an upgrade that raises the door,
// nothing of the new release can end the Engine of the old one, and every
// agent's guarded tool call is refused until a person kills it.
func TestAStopSpeaksTheRunningEnginesDoor(t *testing.T) {
	t.Parallel()
	for _, n := range []int{45, spec.DoorVersion + 1} {
		var stops []spec.EngineCommand
		addr := stoppable(t, n, &stops)
		c := New(addr, Dial{})
		_, err := c.Fleets(t.Context())
		if got, ok := spec.EngineSpeaks(err); !ok || got != n {
			t.Fatalf("door %d's refusal names door %d (%v): %v", n, got, ok, err)
		}
		c.speaks = n
		owned, err := c.Fleets(t.Context())
		if err != nil || len(owned.Fleets) != 1 || owned.Fleets[0].Name != "acme" {
			t.Fatalf("door %d's fleets in its own number: %+v, %v", n, owned, err)
		}
		if err := c.Up(t.Context()); err != nil {
			t.Errorf("door %d, asked if it is up in its own number: %v", n, err)
		}
		q, err := c.Apply(t.Context(), spec.EngineCommand{Command: spec.EngineCommandStop, Plan: spec.EngineMachinePlan(owned.Fleets)})
		if err != nil {
			t.Fatalf("door %d refused the stop: %v", n, err)
		}
		a, done, err := c.Applied(t.Context(), q.ID, time.Second)
		if err != nil || !done || a.Code != 0 {
			t.Errorf("what door %d did: %+v, %v, %v", n, a, done, err)
		}
		if len(stops) != 1 || stops[0].Contract != n || stops[0].Command != spec.EngineCommandStop {
			t.Errorf("door %d was handed %+v, want one stop in its number", n, stops)
		}
	}
	if _, ok := spec.EngineSpeaks(spec.ErrEngineDown); ok {
		t.Error("an Engine that is down gave a door number")
	}
}

// stoppable is the socket of an Engine whose door is number n, which owns
// acme and takes a stop of its own number, kept in stops.
func stoppable(t *testing.T, n int, stops *[]spec.EngineCommand) string {
	t.Helper()
	l, addr := engineSocket(t)
	mux := http.NewServeMux()
	say := func(w http.ResponseWriter, code int, m any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(m)
	}
	mux.HandleFunc("GET "+spec.EngineUpPath, func(w http.ResponseWriter, _ *http.Request) {
		say(w, http.StatusOK, spec.EngineUp{Contract: n})
	})
	mux.HandleFunc("GET "+spec.EngineFleetsPath, func(w http.ResponseWriter, _ *http.Request) {
		say(w, http.StatusOK, spec.EngineFleets{Contract: n, Fleets: []spec.EngineFleet{{Name: "acme", File: "skein.toml"}}})
	})
	mux.HandleFunc("POST "+spec.EngineApplyPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineCommand
		_ = json.NewDecoder(r.Body).Decode(&m)
		if m.Contract != n {
			say(w, http.StatusConflict, spec.EngineRefusal{Contract: n, Error: reasons.DoorMismatch(strconv.Itoa(n), strconv.Itoa(m.Contract))})
			return
		}
		*stops = append(*stops, m)
		say(w, http.StatusOK, spec.EngineQueued{Contract: n, ID: "c1"})
	})
	mux.HandleFunc("GET "+spec.EngineAppliedPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		say(w, http.StatusOK, spec.EngineApplied{Contract: n, ID: r.PathValue("id"), Actions: []spec.EngineAction{{Action: spec.EngineCommandStop, Outcome: spec.EngineActionDone}}})
	})
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: mux}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	return addr
}
