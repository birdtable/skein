package engineclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	suite "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The engine's client keeps what a Host was given through the socket, as
// spec.GivenCopies: a put comes back whole, a kind put empty or never put
// reads as nil, unread, and a kind left nil in a put is left as it was. A
// put that is not whole never reaches the socket, a fleet not owned is the
// engine's refusal, and no engine is ErrEngineDown.
//
// What it costs when this fails: a Host's guard reads a copy the engine
// does not hold, or one that says it was given none when it was given.
func TestTheClientKeepsWhatAHostWasGiven(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{rows: map[string]spec.AgentState{}}
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	var c spec.GivenCopies = AtSocket(state)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	g := spec.Given{
		Config: []spec.GivenConfig{{Agent: "builder-2", Version: "v3", Effective: json.RawMessage(`{"cap":2}`), At: at}},
		Scopes: []spec.GivenScope{{Pattern: "ticket", ExternalID: "acme#7", Scope: json.RawMessage(`{"files":["a.go"]}`), At: at}},
		Limits: []spec.GivenLimit{},
	}
	if err := c.PutGiven(t.Context(), "acme", "box", g); err != nil {
		t.Fatalf("PutGiven: %v", err)
	}
	got, err := c.LastGiven(t.Context(), "acme")
	if want := (spec.Given{Config: g.Config, Scopes: g.Scopes}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LastGiven: %+v (%v), want %+v, the empty and unput kinds nil", got, err, want)
	}
	if err := c.PutGiven(t.Context(), "acme", "box", spec.Given{Scopes: []spec.GivenScope{}}); err != nil {
		t.Fatalf("PutGiven of no scopes: %v", err)
	}
	if got, err := c.LastGiven(t.Context(), "acme"); err != nil || got.Scopes != nil || !reflect.DeepEqual(got.Config, g.Config) {
		t.Errorf("after clearing the scopes: %+v (%v), want the configuration kept and no scopes", got, err)
	}
	if err := c.PutGiven(t.Context(), "acme", "box", spec.Given{Limits: []spec.GivenLimit{{Name: "cap", Amount: -1, At: at}}}); err == nil {
		t.Error("PutGiven of a limit below 0 was taken")
	}
	if err := c.PutGiven(t.Context(), "tidy", "box", g); err == nil || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("PutGiven to a fleet not owned: %v, want the engine's refusal", err)
	}
	if _, err := c.LastGiven(t.Context(), "tidy"); err == nil || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("LastGiven of a fleet not owned: %v, want the engine's refusal", err)
	}
	if _, err := AtSocket(testkit.ShortDir(t)).LastGiven(t.Context(), "acme"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("LastGiven with no engine: %v, want ErrEngineDown", err)
	}
}

// bothKeeper owns acme and tidy, their given copies kept in one fake.
type bothKeeper struct{ rowsKeeper }

func (k *bothKeeper) Ledger(ctx context.Context, fleet string, _ bool) (door.Rows, error) {
	return k.Rows(ctx, fleet)
}

func (k *bothKeeper) Rows(_ context.Context, fleet string) (door.Rows, error) {
	if fleet != "acme" && fleet != "tidy" {
		return nil, fmt.Errorf("%q is %w by this engine", fleet, door.ErrNotOwned)
	}
	return &k.rowsKeeper, nil
}

// The client keeps spec.GivenCopies' promises over the socket, as the
// store does behind it: each promise against an engine of its own.
//
// What it costs when this fails: a Host reads through the socket what the
// port says it never could, or misses what it says it would.
func TestTheClientKeepsTheGivenCopiesContract(t *testing.T) {
	t.Parallel()
	suite.GivenCopies(t, func(t *testing.T) spec.GivenCopies {
		t.Helper()
		state := testkit.ShortDir(t)
		d, err := door.Open(t.Context(), door.Dir(state), &bothKeeper{rowsKeeper{rows: map[string]spec.AgentState{}}})
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Serve(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		return AtSocket(state)
	})
}
