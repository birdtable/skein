package process

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stuck is databases whose fleets' Close does not return until let is closed.
type stuck struct {
	*opened
	let chan struct{}
}

func (s stuck) Fleet(ctx context.Context, name string) (FleetDatabase, error) {
	db, err := s.opened.Fleet(ctx, name)
	if err != nil {
		return nil, err
	}
	return stuckDB{FleetDatabase: db, let: s.let}, nil
}

type stuckDB struct {
	FleetDatabase
	let chan struct{}
}

func (d stuckDB) Close() error { <-d.let; return nil }

// An ending Engine whose database close never returns ends all the same
// within its limit, says which database, and abandons it.
//
// What it costs when this fails: skein engine stop gives up, the Engine
// stays, stuck, holding its lock, and no new one starts.
func TestAnEndingEngineLeavesACloseThatDoesNotReturn(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dbs := stuck{opened: &opened{}, let: make(chan struct{})}
	t.Cleanup(func() { close(dbs.let) })
	heard := make(chan string, 1)
	done := make(chan error, 1)
	var said, abandoned []string // read once Run has returned
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	go func() {
		done <- Run(ctx, Config{Folder: folder, Databases: dbs, CloseLimit: 50 * time.Millisecond,
			Say:       func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) },
			Abandon:   func() { abandoned = append(abandoned, "abandoned") },
			Listening: func(addr string) { heard <- addr }})
	}()
	var addr string
	select {
	case addr = <-heard:
	case err := <-done:
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: the refusal is what it gives
		}
		t.Fatalf("Run returned before it listened: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not listen within 10 s")
	}
	var owned spec.EngineFleets
	body := fmt.Sprintf(`{"contract":%d,"name":"acme","file":%q}`, spec.DoorVersion, roster(t, "skein.toml"))
	if code := ask(t, addr, door.OwnPath, body, &owned); code != http.StatusOK {
		t.Fatalf("own acme: %d %+v", code, owned)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, spec.ErrNotClosed) {
			t.Errorf("the stop: %v, want %v", err, spec.ErrNotClosed)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not end within 10 s with a close that does not return")
	}
	if !slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, "acme's database") }) {
		t.Errorf("it said %q, naming no database", said)
	}
	if len(abandoned) != 1 {
		t.Errorf("abandoned %d times, want once", len(abandoned))
	}
}

// unclosing is a fleet database whose Close says it has not returned.
type unclosing struct{ FleetDatabase }

func (unclosing) Close() error { return spec.ErrNotClosed }

// restorer counts the restores asked of it.
type restorer struct {
	Copier
	n *int
}

func (r restorer) Restore(context.Context, string, string) (string, error) { *r.n++; return "", nil }

// A restore of a database whose close has not returned fails and says so: the
// file is not replaced or opened again, and the fleet stays owned.
func TestARestoreLeavesADatabaseWhoseCloseHasNotReturned(t *testing.T) {
	t.Parallel()
	var restores int
	f := NewFleets(time.Now)
	f.owned["acme"] = spec.EngineFleet{Name: "acme"}
	f.dbs["acme"] = unclosing{}
	f.copier = restorer{n: &restores}
	f.open = func(string) (FleetDatabase, error) {
		t.Error("it opened the database again")
		return nil, spec.ErrNotClosed
	}
	if _, err := f.Restore(t.Context(), "acme", "backup"); !errors.Is(err, spec.ErrNotClosed) {
		t.Errorf("the restore: %v, want %v", err, spec.ErrNotClosed)
	}
	if _, ok := f.owned["acme"]; !ok || restores != 0 {
		t.Errorf("owned %v, restores %d: want still owned and none", ok, restores)
	}
}
