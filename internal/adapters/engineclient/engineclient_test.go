package engineclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// served is a client of a door, in a sockets folder of the test's own,
// answered by the engine's own keeper until the test ends. A system with
// no Unix socket refuses the door by name, and the test ends there.
func served(t *testing.T) (spec.EngineDoor, string) {
	t.Helper()
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(state), process.NewFleets(time.Now))
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return At(state), state
}

// The client finds the door from skein's sockets folder alone, is answered "up"
// in this binary's contract, has a fleet owned and let go, and says the
// engine's refusal in the engine's words.
func TestTheClientAsksTheEnginesDoor(t *testing.T) {
	t.Parallel()
	c, state := served(t)
	ctx := t.Context()
	if err := c.Up(ctx); err != nil {
		t.Fatalf("Up: %v", err)
	}
	roster := filepath.Join(state, "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := c.Own(ctx, "acme", roster)
	if err != nil {
		t.Fatalf("Own: %v", err)
	}
	if got.Contract != spec.ContractVersion || len(got.Fleets) != 1 || got.Fleets[0].Name != "acme" || got.Fleets[0].File != roster {
		t.Fatalf("Own answered %+v, want acme at %s", got, roster)
	}
	if _, err := c.Own(ctx, "acme", "skein.toml"); err == nil || !strings.Contains(err.Error(), "refused") || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("Own of a relative roster: %v, want the engine's refusal in its words", err)
	}
	if got, err = c.LetGo(ctx, "acme"); err != nil || len(got.Fleets) != 0 {
		t.Fatalf("LetGo: %+v, %v; want none owned", got, err)
	}
	if _, err := c.LetGo(ctx, "acme"); !errors.Is(err, spec.ErrEngineNotOwned) || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("LetGo of a fleet not owned: %v, want ErrEngineNotOwned with the engine's words", err)
	}
}

// With no engine at the socket, each call is ErrEngineDown, naming the
// socket, and returns at once.
func TestNoEngineIsDown(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	c := At(state)
	for name, call := range map[string]func(context.Context) error{
		"Up":    c.Up,
		"Own":   func(ctx context.Context) error { _, err := c.Own(ctx, "acme", "/acme/skein.toml"); return err },
		"LetGo": func(ctx context.Context) error { _, err := c.LetGo(ctx, "acme"); return err },
	} {
		err := call(t.Context())
		if !errors.Is(err, spec.ErrEngineDown) || !strings.Contains(err.Error(), filepath.Join(door.Dir(state), door.Name)) {
			t.Errorf("%s with no engine: %v, want ErrEngineDown naming the socket", name, err)
		}
	}
}

// An answer of another contract is refused, naming both.
func TestAnotherContractIsRefused(t *testing.T) {
	t.Parallel()
	if err := contract(spec.ContractVersion); err != nil {
		t.Errorf("this contract: %v", err)
	}
	err := contract(spec.ContractVersion + 1)
	if err == nil || !strings.Contains(err.Error(), "contract") {
		t.Errorf("another contract: %v, want it refused by name", err)
	}
}

// A client with no socket to ask answers each call with why, and is not
// down: the command says the reason, and starts no Engine for it.
//
// What it costs when this fails: a person's command starts the Engine's
// unit over and over where its socket can have no folder, or says nothing.
func TestARefusedClientAnswersEachCallWithWhy(t *testing.T) {
	t.Parallel()
	why := errors.New("the temp folder is another account's")
	c := Ask("/s", why)
	for name, call := range map[string]func(context.Context) error{
		"Up":    c.Up,
		"Own":   func(ctx context.Context) error { _, err := c.Own(ctx, "acme", "/acme/skein.toml"); return err },
		"LetGo": func(ctx context.Context) error { _, err := c.LetGo(ctx, "acme"); return err },
	} {
		if err := call(t.Context()); !errors.Is(err, why) || errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%s: %v, want %v and not down", name, err, why)
		}
	}
}
