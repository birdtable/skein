package engineclient

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A skein of door N+1 calling the Engine's door of N is refused, and so is
// an Engine of door N+1 answering a skein of N: each side ends in the
// door's own sentence, as spec.ErrDoorMismatch, naming the Engine and the
// line to type.
//
// What it costs when this fails: a skein and an Engine of two releases
// talk past each other, or the refusal says to update the plugin, which
// does nothing for an Engine still running the release before.
func TestADoorMismatchIsRefusedEitherWay(t *testing.T) {
	t.Parallel()
	n := spec.DoorVersion
	running, _ := served(t)
	newer := running.(Client)
	ask := spec.HookAsk{Contract: n + 1, ID: "q1", Runtime: "claude", Event: "PreToolUse", Payload: []byte(`{}`)}
	_, err := newer.AskHook(t.Context(), ask)
	mismatch(t, "a skein of N+1 asking the door of N", err, reasons.DoorMismatch(strconv.Itoa(n), strconv.Itoa(n+1)))
	err = newer.write(t.Context(), spec.EngineSeenPath, spec.EngineSeen{Contract: n + 1, Project: "acme", Machine: "box", Agent: "hub", At: time.Now()})
	mismatch(t, "a skein of N+1 writing to the door of N", err, reasons.DoorMismatch(strconv.Itoa(n), strconv.Itoa(n+1)))

	older := New(ofDoor(t, n+1), Dial{})
	want := reasons.DoorMismatch(strconv.Itoa(n+1), strconv.Itoa(n))
	mismatch(t, "a skein of N asking the door of N+1 if it is up", older.Up(t.Context()), want)
	_, err = older.AskHook(t.Context(), spec.HookAsk{Contract: n, ID: "q1", Runtime: "claude", Event: "PreToolUse", Payload: []byte(`{}`)})
	mismatch(t, "a skein of N asking the door of N+1", err, want)
	mismatch(t, "a skein of N writing to the door of N+1", older.SeeAgent(t.Context(), "acme", "box", "hub", time.Now()), want)
}

// mismatch holds err to spec.ErrDoorMismatch whose text is want alone.
func mismatch(t *testing.T, what string, err error, want string) {
	t.Helper()
	if !errors.Is(err, spec.ErrDoorMismatch) || err.Error() != want {
		t.Errorf("%s: %v, want %q", what, err, want)
	}
}

// engineSocket listens at an address of its own as the Engine's door does, on
// this system's kind of local socket, and gives that address.
func engineSocket(t *testing.T) (net.Listener, string) {
	t.Helper()
	addr, err := listen.Local(testkit.ShortDir(t), door.Name)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	l, err := listen.Listen(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, addr
}

// ofDoor is the socket of an Engine whose door is number n: it refuses a
// message of another number as the door does, and answers "up" in its own.
func ofDoor(t *testing.T, n int) string {
	t.Helper()
	l, addr := engineSocket(t)
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(spec.EngineUp{Contract: n})
			return
		}
		var m struct {
			Contract int `json:"contract"`
		}
		_ = json.NewDecoder(r.Body).Decode(&m)
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(spec.EngineRefusal{Contract: n, Error: reasons.DoorMismatch(strconv.Itoa(n), strconv.Itoa(m.Contract))})
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	return addr
}
