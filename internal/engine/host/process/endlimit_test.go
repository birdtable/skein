package process

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stuck is databases whose fleets' Close does not return until let is closed.
type stuck struct {
	*opened
	let chan struct{}
	// closing, where set, is told as a Close begins.
	closing chan struct{}
}

func (s stuck) Fleet(ctx context.Context, name string) (FleetDatabase, error) {
	db, err := s.opened.Fleet(ctx, name)
	if err != nil {
		return nil, err
	}
	return stuckDB{FleetDatabase: db, let: s.let, closing: s.closing}, nil
}

type stuckDB struct {
	FleetDatabase
	let, closing chan struct{}
}

func (d stuckDB) Close() error {
	tellNow(d.closing)
	<-d.let
	return nil
}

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
	var kept spec.EngineStop     // the same
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	go func() {
		done <- Run(ctx, Config{Folder: folder, Databases: dbs, CloseLimit: 50 * time.Millisecond,
			Say:       func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) },
			Stopped:   func(s spec.EngineStop) error { kept = s; return nil },
			Abandon:   func(asked bool) { abandoned = append(abandoned, fmt.Sprintf("asked %t", asked)) },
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
		if !errors.Is(err, spec.ErrNotClosed) || !EndWasAsked(err) || kept.Error == "" {
			t.Errorf("the stop: %v, kept as %+v, want %v, as an end that was asked for", err, kept, spec.ErrNotClosed)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not end within 10 s with a close that does not return")
	}
	if !slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, "acme's database") }) {
		t.Errorf("it said %q, naming no database", said)
	}
	if !slices.Equal(abandoned, []string{"asked true"}) || kept.Reason != spec.EngineStopSignal || !strings.Contains(kept.Cut, "acme's database") {
		t.Errorf("abandoned %v and kept as %+v, want once, as a signal's, cut at acme's database", abandoned, kept)
	}
}

// unclosing is a fleet database whose Close says it has not returned.
type unclosing struct{ FleetDatabase }

func (unclosing) Close() error { return spec.ErrNotClosed }

// restorer counts the restores asked of it.
type restorer struct {
	Upkeep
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
	f.upkeep = restorer{n: &restores}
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

// restoring is an Upkeep that restores: a restore closes the fleet's
// database under the fleets' lock.
type restoring struct{ Upkeep }

func (restoring) Sweep(context.Context, spec.HeldDatabases)     {}
func (restoring) Measure(context.Context, spec.HeldDatabases)   {}
func (restoring) Scheduled(context.Context, spec.HeldDatabases) {}
func (restoring) Tidying() bool                                 { return false }

func (restoring) Restore(context.Context, string, string) (string, error) { return "", nil }

// An Engine told to stop while a close holds the fleets' lock ends all the
// same: its stop waits for that lock before it reaches its own closes.
//
// What it costs when this fails: skein engine stop gives up, and the Engine
// stays until the database's own bound, or for good.
func TestAnEngineStoppedWhileACloseHoldsItsFleetsStillEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dbs := stuck{opened: &opened{}, let: make(chan struct{}), closing: make(chan struct{}, 1)}
	heard := make(chan string, 1)
	done := make(chan error, 1)
	abandoned := make(chan []string, 2) // what the databases had done by then: the process ends there
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	go func() {
		done <- Run(ctx, Config{Folder: folder, Databases: dbs, Upkeep: restoring{}, CloseLimit: 2 * time.Second, // half of it is the other databases', which a loaded machine needs
			Abandon:   func(bool) { abandoned <- dbs.said() },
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
	file := roster(t, "skein.toml")
	var owned spec.EngineFleets
	body := fmt.Sprintf(`{"contract":%d,"name":"acme","file":%q}`, spec.DoorVersion, file)
	if code := ask(t, addr, door.OwnPath, body, &owned); code != http.StatusOK {
		t.Fatalf("own acme: %d %+v", code, owned)
	}
	asked := make(chan struct{})
	go func() { // answers only once the close returns, if at all
		defer close(asked)
		body := fmt.Sprintf(`{"contract":%d,"name":"acme","backup":%q}`, spec.DoorVersion, file)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://engine"+spec.EngineRestorePath, strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return
		}
		client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial.Local(ctx, addr)
		}}}
		if res, err := client.Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	select {
	case <-dbs.closing:
	case <-time.After(10 * time.Second):
		t.Fatal("the restore did not close acme's database within 10 s")
	}
	cancel()
	select {
	case did := <-abandoned:
		if !slices.Contains(did, "close machine") {
			t.Errorf("abandoned with the machine's database open: %q", did)
		}
	case <-time.After(10 * time.Second):
		t.Error("the stop did not give up on the close within 10 s")
	}
	close(dbs.let)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not end once the close returned")
	}
	<-asked
}

// stuckOne is databases of which only acme's Close never returns.
type stuckOne struct{ stuck }

func (s stuckOne) Fleet(ctx context.Context, name string) (FleetDatabase, error) {
	if name == "acme" {
		return s.stuck.Fleet(ctx, name)
	}
	return s.opened.Fleet(ctx, name)
}

// One close that never returns keeps no other database open: every other
// fleet's and the machine's are closed within the limit, and only the stuck
// one is named. It is the same while something never lets the databases go,
// as a let-go whose close hangs does.
//
// What it costs when this fails: a healthy database is left open as the
// Engine ends, for one that could not close.
func TestOneStuckCloseKeepsNoOtherDatabaseOpen(t *testing.T) {
	t.Parallel()
	for name, how := range map[string]string{"closing": "", "while the databases are held": "held", "under a restore": "restore"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dbs := stuckOne{stuck{opened: &opened{}, let: make(chan struct{}), closing: make(chan struct{}, 1)}}
			let := sync.OnceFunc(func() { close(dbs.let) })
			t.Cleanup(let)
			var said []string
			c := Config{Databases: dbs, CloseLimit: 2 * time.Second,
				Say: func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }}
			f := NewFleets(time.Now)
			closes, err := openDatabases(t.Context(), c, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, fleet := range []string{"acme", "tidy", "zeta"} {
				if f.dbs[fleet], err = dbs.Fleet(t.Context(), fleet); err != nil {
					t.Fatal(err)
				}
			}
			switch how {
			case "held":
				f.copying.RLock()
			case "restore":
				f.owned["acme"], f.upkeep = spec.EngineFleet{Name: "acme"}, restoring{}
				done := make(chan struct{})
				go func() {
					defer close(done)
					_, _ = f.Restore(context.Background(), "acme", "backup")
				}()
				t.Cleanup(func() { let(); <-done })
				<-dbs.closing
			}
			if err := endCloses(c, f, closes, func(string) bool { return true }); !errors.Is(err, spec.ErrNotClosed) {
				t.Errorf("the closes: %v, want %v", err, spec.ErrNotClosed)
			}
			got := dbs.said()
			for _, want := range []string{"close tidy", "close zeta", "close machine"} {
				if !slices.Contains(got, want) {
					t.Errorf("%q is not among %q", want, got)
				}
			}
			if len(said) != 1 || !strings.Contains(said[0], "acme's database") ||
				strings.Contains(said[0], "tidy") || strings.Contains(said[0], "zeta") || strings.Contains(said[0], "machine") {
				t.Errorf("it said %q, want acme's database alone", said)
			}
		})
	}
}
