//go:build cgo

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Host's timer that came due while no engine ran fires once the engine
// owns its fleet again, late, and says how late: a delivery retry of an
// agent running here with a note held nudges its hook, and is set again.
//
// What it costs when this fails: a timer kept in the fleet's database is
// never read back after a restart, so a parked agent is never woken and a
// note the hook missed waits until the session stops.
func TestATimerDueWhileTheEngineWasDownFiresLate(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")})
	getenv := func(k string) string { return env[k] }
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	machine, now := event.LocalMachine(), time.Now().UTC()
	db, err := store.OpenFleetWriter(t.Context(), d, "tidy")
	if err != nil {
		t.Fatal(err)
	}
	for _, put := range []error{
		db.PutAgentState(t.Context(), spec.AgentState{Project: "tidy", Agent: "builder-2", Machine: machine, State: spec.AgentRunning,
			Session: "s-1", Launcher: "tmux", Since: now.Add(-2 * time.Hour), Seen: now}),
		db.PutHostTimer(t.Context(), spec.HostTimer{Project: "tidy", Machine: machine, Agent: "builder-2", Kind: spec.TimerDeliverRetry,
			Ref: "m1", FiresAt: now.Add(-time.Hour), SetAt: now.Add(-time.Hour)}),
		db.HoldNote(t.Context(), spec.HeldNote{Project: "tidy", Machine: machine, Agent: "builder-2",
			ID: "m1", At: now, From: "hub", Text: "take the next ticket"}),
		db.Close(),
	} {
		if put != nil {
			t.Fatal(put)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said, noLoop) }()
	until := func(what string, ok func(string) bool) {
		t.Helper()
		limit := time.After(15 * time.Second)
		for !ok(said.String()) {
			select {
			case <-said.wrote:
			case code := <-done:
				done <- code
				if strings.Contains(said.String(), door.ErrNotHere.Error()) {
					t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
				}
				t.Fatalf("it exited %d before %s: %q", code, what, said.String())
			case <-limit:
				t.Fatalf("not %s within 15 s: %q", what, said.String())
			}
		}
	}
	until("listening", func(s string) bool { return strings.Contains(s, "listening at ") })
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := engineclient.AtSocket(d.State).Own(t.Context(), spec.Fleet{Name: "tidy", File: file}); err != nil {
		t.Fatalf("own tidy: %v", err)
	}
	until("the timer fired", func(s string) bool { return strings.Contains(s, "builder-2's deliver_retry timer fired") })
	if s := said.String(); !strings.Contains(s, "tidy: builder-2's deliver_retry timer fired 1h0m") ||
		!strings.Contains(s, "s late: builder-2 runs with 1 held: its hook was nudged to take them (try 1)") {
		t.Errorf("the late timer's line:\n%s", s)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("the stop: %d %q", code, said.String())
	}

	db, err = store.OpenFleetWriter(t.Context(), d, "tidy")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	timers, err := db.HostTimers(t.Context(), "tidy", machine)
	if err != nil || len(timers) != 1 || timers[0].Attempts != 1 || !timers[0].FiresAt.After(now) {
		t.Errorf("the retry after it fired: %+v, %v; want it tried once and due again", timers, err)
	}
}
