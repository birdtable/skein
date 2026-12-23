package engineclient

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// served is a client of a door in a sockets folder of the test's own,
// recorded in a state folder of its own, answered by the engine's own
// keeper until the test ends. A system with no Unix socket refuses the door
// by name, and the test ends there.
func served(t *testing.T) (spec.EngineDoor, string) {
	t.Helper()
	state, sockets := testkit.ShortDir(t), testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(sockets), process.NewFleets(time.Now))
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return At(state), state
}

// The client finds the door from the state folder's record alone, is answered "up"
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
	got, err := c.Own(ctx, spec.Fleet{Name: "acme", File: roster})
	if err != nil {
		t.Fatalf("Own: %v", err)
	}
	if got.Contract != spec.DoorVersion || len(got.Fleets) != 1 || got.Fleets[0].Name != "acme" || got.Fleets[0].File != roster {
		t.Fatalf("Own answered %+v, want acme at %s", got, roster)
	}
	if _, err := c.Own(ctx, spec.Fleet{Name: "acme", File: "skein.toml"}); err == nil || !strings.Contains(err.Error(), "refused") || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("Own of a relative roster: %v, want the engine's refusal in its words", err)
	}
	if got, err = c.LetGo(ctx, "acme"); err != nil || len(got.Fleets) != 0 {
		t.Fatalf("LetGo: %+v, %v; want none owned", got, err)
	}
	if _, err := c.LetGo(ctx, "acme"); !errors.Is(err, spec.ErrEngineNotOwned) || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("LetGo of a fleet not owned: %v, want ErrEngineNotOwned with the engine's words", err)
	}
}

// With no record of a socket, or a record of one nothing listens at, each
// call is ErrEngineDown, naming the record or the socket, and returns at
// once.
func TestNoEngineIsDown(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	c := At(state)
	gone := filepath.Join(testkit.ShortDir(t), door.Name)
	for _, tc := range []struct{ what, names string }{
		{"no record", door.RecordFile(state)},
		{"a record of a socket gone", gone},
	} {
		if tc.names == gone {
			if err := door.Record(state, gone); err != nil {
				t.Fatal(err)
			}
		}
		for name, call := range map[string]func(context.Context) error{
			"Up": c.Up,
			"Own": func(ctx context.Context) error {
				_, err := c.Own(ctx, spec.Fleet{Name: "acme", File: "/acme/skein.toml"})
				return err
			},
			"LetGo": func(ctx context.Context) error { _, err := c.LetGo(ctx, "acme"); return err },
			// a write waits spec.EngineWriteWait for an Engine that answers, never for one that is not there
			"PutConfig": func(ctx context.Context) error {
				return AtSocket(state).PutConfig(ctx, spec.ConfigRow{Project: "acme", Agent: "hub", Kind: spec.ConfigEffective, Key: "aaaaaaaaaaaa", Body: []byte("{}"), At: time.Now()})
			},
			"PutBinding": func(ctx context.Context) error {
				return AtSocket(state).PutBinding(ctx, spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-1"})
			},
			"HoldNote": func(ctx context.Context) error {
				return AtSocket(state).HoldNote(ctx, spec.HeldNote{Project: "acme", Machine: "box", Agent: "hub"})
			},
		} {
			if err := call(t.Context()); !errors.Is(err, spec.ErrEngineDown) || !strings.Contains(err.Error(), tc.names) {
				t.Errorf("%s with %s: %v, want ErrEngineDown naming %s", name, tc.what, err, tc.names)
			}
		}
	}
}

// A record that is no plain file, or that another account may write, is not
// followed: the call is refused naming the record, and is not ErrEngineDown,
// so no Engine is started for it. Who may write is read here from a file's
// mode, where the system keeps one.
//
// What it costs when this fails: another account rewrites the record and a
// person's commands hand their fleets to its socket.
func TestARecordAnotherAccountMayWriteIsNotFollowed(t *testing.T) {
	t.Parallel()
	c, state := served(t)
	record := door.RecordFile(state)
	notFollowed := func(what string) {
		if err := c.Up(t.Context()); err == nil || errors.Is(err, spec.ErrEngineDown) || !strings.Contains(err.Error(), record) {
			t.Errorf("Up with a record %s: %v, want it refused naming the record", what, err)
		}
	}
	if testkit.KeepsModes(t) {
		if err := os.Chmod(record, 0o622); err != nil {
			t.Fatal(err)
		}
		notFollowed("others may write")
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	testkit.Socket(t, record)
	notFollowed("that is no plain file")
}

// An answer of another contract is refused in the contract's own sentence,
// this binary the caller, as the engine says it of a request.
//
// What it costs when this fails: one mismatch reads two ways, by which side
// saw it first.
func TestAnotherContractIsRefused(t *testing.T) {
	t.Parallel()
	if err := contract(spec.DoorVersion); err != nil {
		t.Errorf("this contract: %v", err)
	}
	err := contract(spec.DoorVersion + 1)
	want := reasons.DoorMismatch(strconv.Itoa(spec.DoorVersion+1), strconv.Itoa(spec.DoorVersion))
	if !errors.Is(err, spec.ErrDoorMismatch) || err.Error() != want {
		t.Errorf("another contract: %v, want %q", err, want)
	}
}

// Await follows the record as it changes: with the record a stopped engine
// left naming a socket nothing listens on, in a folder built from another
// TMPDIR, an engine that opens its door in a folder of its own and records
// it within the wait is found and answers.
//
// What it costs when this fails: a start hands the fleet to the
// Engine's login unit, whose environment's TMPDIR is not the shell's, and
// waits out its whole start on the socket the shell's own Engine left, so
// the hand-over fails while the new Engine answers.
func TestAwaitFollowsARecordThatMovesToAnotherFolder(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	if err := door.Record(state, filepath.Join(door.Dir(testkit.ShortDir(t)), door.Name)); err != nil {
		t.Fatal(err)
	}
	dialled := make(chan struct{})
	c := AtSocket(state)
	c.dial = firstDial{LocalDialer: Dial{}, once: &sync.Once{}, dialled: dialled}
	waited := make(chan error, 1)
	go func() { waited <- c.Await(t.Context(), time.Now().Add(10*time.Second)) }()
	<-dialled // the wait has read the old record and dialled it
	d, err := door.Open(t.Context(), door.Dir(testkit.ShortDir(t)), process.NewFleets(time.Now))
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
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	if err := <-waited; err != nil {
		t.Errorf("Await with the record moved to %s: %v, want the new engine found", d.Addr(), err)
	}
}

// firstDial is a LocalDialer that closes dialled as its first Until starts.
type firstDial struct {
	LocalDialer
	once    *sync.Once
	dialled chan struct{}
}

func (f firstDial) Until(ctx context.Context, addr string, by time.Time) (net.Conn, error) {
	f.once.Do(func() { close(f.dialled) })
	return f.LocalDialer.Until(ctx, addr, by)
}

// An Engine that takes a call and never answers ends the call at its wait,
// in words that name the call and how long it was given, not a bare
// deadline.
//
// What it costs when this fails: a command on a machine whose Engine hangs
// says "context deadline exceeded" and nothing of what it waited for, or
// how long.
func TestAHungEngineIsNamedWithTheWaitItWasGiven(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	addr, l := answering(t, testkit.ShortDir(t))
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() }) // held open unanswered, as a hung Engine does
		}
	}()
	if err := door.Record(state, addr); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	err := AtSocket(state).PutConfig(ctx, spec.ConfigRow{Project: "acme", Agent: "hub", Kind: spec.ConfigEffective, Key: "aaaaaaaaaaaa", Body: []byte("{}"), At: time.Now()})
	// The words name what the wait had left as the request went out: the
	// 300ms given, less the work before it, which a loaded machine makes long.
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), spec.EngineConfigPutPath) || !waitedWithin(err, 300*time.Millisecond) {
		t.Errorf("a write to a hung Engine: %v, want it to name %s and a wait within (0, 300ms]", err, spec.EngineConfigPutPath)
	}
}

// waitedWithin is whether err names a wait, "within <d>:", of more than
// nothing and at most given.
func waitedWithin(err error, given time.Duration) bool {
	_, after, ok := strings.Cut(err.Error(), " within ")
	if !ok {
		return false
	}
	word, _, _ := strings.Cut(after, ":")
	d, perr := time.ParseDuration(word)
	return perr == nil && d > 0 && d <= given
}
