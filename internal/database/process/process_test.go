package process_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const hang = time.Minute // a wait past it is a hang, not a limit

// opener is the databases of a test: each open is told to began, then waits
// for go on where the test holds it, then ends as fails says.
type opener struct {
	mu     sync.Mutex
	fails  map[string]error
	opened map[string]int
	closed []string
	began  chan string
	goOn   chan struct{} // nil holds none
}

func (o *opener) Open(ctx context.Context, name string) (io.Closer, error) {
	o.mu.Lock()
	o.opened[name]++
	err := o.fails[name]
	o.mu.Unlock()
	if o.goOn != nil {
		o.began <- name
		select {
		case <-o.goOn:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return closer(func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.closed = append(o.closed, name)
	}), nil
}

type closer func()

func (c closer) Close() error { c(); return nil }

// a one is a skein-database run in the test's own process.
type one struct {
	*databaseclient.Program
	config process.Config
	ended  chan error
	stop   context.CancelFunc
}

// start runs one on o until t ends, and is back once it serves.
func start(t *testing.T, o *opener, rest time.Duration) one {
	t.Helper()
	if o.opened == nil {
		o.opened = map[string]int{}
	}
	return serve(t, process.Config{Databases: o, Waiting: func() (int, error) { return 3, nil }, Rest: rest})
}

// serve runs one as c says until t ends, in folders of its own where c names
// none, and is back once it serves.
func serve(t *testing.T, c process.Config) one {
	t.Helper()
	serving := make(chan struct{})
	if c.State == "" {
		c.State, c.Sockets = isolate.TempDir(t), testkit.ShortDir(t)
	}
	c.Start, c.Build = "then", "a build"
	c.Step = func(s string) {
		if s == process.StepServing {
			close(serving)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- process.Run(ctx, c); close(ended) }()
	client := databaseclient.At(c.State)
	t.Cleanup(func() {
		client.Close()
		cancel()
		<-ended
	})
	select {
	case <-serving:
	case err := <-ended:
		t.Fatalf("it ended as it started: %v", err)
	case <-time.After(hang):
		t.Fatal("it never served")
	}
	return one{Program: client, config: c, ended: ended, stop: cancel}
}

// end waits for it to end by itself.
func (o one) end(t *testing.T) {
	t.Helper()
	select {
	case err := <-o.ended:
		if err != nil {
			t.Errorf("it ended on %v", err)
		}
	case <-time.After(hang):
		t.Fatal("it did not end after its rest")
	}
}

// runsFor holds it to running on for d.
func (o one) runsFor(t *testing.T, d time.Duration, while string) {
	t.Helper()
	select {
	case err := <-o.ended:
		t.Fatalf("it ended %s: %v", while, err)
	case <-time.After(d):
	}
}

// It stays while a connection is open, a call in it or not, and ends once
// its rest has passed after the last one closed, each database closed.
//
// What it costs when this fails: it ends under a client between two calls,
// or never ends and holds its memory for good.
func TestItEndsItsRestAfterTheLastConnectionClosed(t *testing.T) {
	t.Parallel()
	const rest = 200 * time.Millisecond
	o := &opener{}
	it := start(t, o, rest)
	if err := it.Open(t.Context(), "machine"); err != nil {
		t.Fatal(err)
	}
	it.runsFor(t, 3*rest, "with a connection open and no call in it")
	it.Close()
	it.end(t)
	if !slices.Equal(o.closed, []string{"machine"}) {
		t.Errorf("it closed %q, want machine", o.closed)
	}
}

// An open under way keeps it, though whoever asked has gone, and its health
// answers meanwhile.
//
// What it costs when this fails: a database that takes longer to open than
// its asker waits is never opened, or looks hung and is ended mid-open.
func TestAnOpenUnderWayKeepsItAndItsHealthAnswers(t *testing.T) {
	t.Parallel()
	const rest = 200 * time.Millisecond
	gone, leave := context.WithCancel(t.Context())
	defer leave()
	var (
		o     *opener
		it    one
		asked chan error
	)
	for try, began := 1, false; !began; try++ { // one that rested before a busy runner asked it says nothing: another is asked
		o, asked = &opener{began: make(chan string, 1), goOn: make(chan struct{})}, make(chan error, 1)
		it = start(t, o, rest)
		go func() { asked <- it.Open(gone, "fleet-acme") }()
		select {
		case <-o.began:
			began = true
		case err := <-asked:
			if try == 5 {
				t.Fatalf("five were asked, and none began to open: %v", err)
			}
		}
	}
	if h, err := it.Health(t.Context()); err != nil || h.Build != "a build" || h.Waiting != 3 || len(h.Broken) != 0 {
		t.Errorf("its health while a database opens is %+v, %v", h, err)
	}
	leave()
	if err := <-asked; !errors.Is(err, context.Canceled) {
		t.Errorf("an asker that left was told %v", err)
	}
	it.Close()
	it.runsFor(t, 3*rest, "with an open under way")
	close(o.goOn)
	it.end(t)
	if !slices.Equal(o.closed, []string{"fleet-acme"}) {
		t.Errorf("it closed %q, want fleet-acme", o.closed)
	}
}

// A database that does not open is named with its reason, the others are
// served, and it is opened again at the next ask. One nobody made is missing
// and not broken.
//
// What it costs when this fails: one damaged fleet stops every fleet, or
// stays refused once its file is put back.
func TestABrokenDatabaseIsNamedAndTheOthersAreServed(t *testing.T) {
	t.Parallel()
	o := &opener{fails: map[string]error{"fleet-acme": errors.New("its file is damaged"), "fleet-none": process.ErrNoDatabase}}
	it := start(t, o, 0)
	if err := it.Open(t.Context(), "fleet-acme"); err == nil || !strings.Contains(err.Error(), "its file is damaged") {
		t.Errorf("a broken database's ask is told %v, want its reason", err)
	}
	if err := it.Open(t.Context(), "fleet-none"); err == nil || !strings.Contains(err.Error(), process.ErrNoDatabase.Error()) {
		t.Errorf("a missing database's ask is told %v", err)
	}
	if err := it.Open(t.Context(), "fleet-tidy"); err != nil {
		t.Errorf("a database beside a broken one: %v", err)
	}
	h, err := it.Health(t.Context())
	if err != nil || len(h.Broken) != 1 || h.Broken[0].Name != "fleet-acme" || h.Broken[0].Reason != "its file is damaged" {
		t.Errorf("its health names %+v broken, %v, want fleet-acme and why", h.Broken, err)
	}
	o.mu.Lock()
	delete(o.fails, "fleet-acme")
	o.mu.Unlock()
	if err := it.Open(t.Context(), "fleet-acme"); err != nil {
		t.Errorf("a mended database: %v", err)
	}
	if h, err := it.Health(t.Context()); err != nil || len(h.Broken) != 0 {
		t.Errorf("its health names %+v broken once mended, %v", h.Broken, err)
	}
}

// However many ask for a database at once, it is opened once.
//
// What it costs when this fails: two opens of one DuckDB file in one
// process, two writers over one database.
func TestADatabaseOpensOnceForAllWhoAsk(t *testing.T) {
	t.Parallel()
	o := &opener{began: make(chan string, 8), goOn: make(chan struct{})}
	it := start(t, o, 0)
	asked := make(chan error, 8)
	for range cap(asked) {
		go func() { asked <- it.Open(t.Context(), "machine") }()
	}
	<-o.began
	close(o.goOn)
	for range cap(asked) {
		if err := <-asked; err != nil {
			t.Error(err)
		}
	}
	if o.opened["machine"] != 1 {
		t.Errorf("it was opened %d times", o.opened["machine"])
	}
}

// A second start beside a running one is refused, and the first serves on.
//
// What it costs when this fails: two processes write one user's databases.
func TestASecondStartIsRefused(t *testing.T) {
	t.Parallel()
	it := start(t, &opener{}, 0)
	second := it.config
	second.Step = nil
	if err := process.Run(t.Context(), second); !errors.Is(err, process.ErrRunning) {
		t.Errorf("a second start: %v, want it refused as running", err)
	}
	if _, err := it.Health(t.Context()); err != nil {
		t.Errorf("the first, after a second start: %v", err)
	}
}

// A name that is no database's opens nothing.
//
// What it costs when this fails: a name nobody declared reaches the disk.
func TestANameThatIsNoDatabasesIsRefused(t *testing.T) {
	t.Parallel()
	o := &opener{}
	it := start(t, o, 0)
	for _, name := range []string{"", "acme", "fleet-", "machine/x"} {
		if err := it.Open(t.Context(), name); err == nil || !strings.Contains(err.Error(), "names no database") {
			t.Errorf("%q: %v, want it refused", name, err)
		}
	}
	if len(o.opened) != 0 {
		t.Errorf("it opened %v", o.opened)
	}
}

// An order of upkeep reaches the upkeep with the database its path names, and
// one for a name that is no database's does not.
//
// What it costs when this fails: a backup is taken of another fleet than the
// one asked for, or a made-up name reaches the disk.
func TestAnOrderIsOfTheDatabaseItNames(t *testing.T) {
	t.Parallel()
	o := &opener{opened: map[string]int{}}
	names := make(chan string, 10)
	c := serve(t, process.Config{Databases: o, Waiting: func() (int, error) { return 0, nil },
		Upkeep: func(ctx context.Context, name string, db spec.OrderedDatabase, _ spec.DatabaseMessage) spec.DatabaseAnswer {
			names <- name
			if _, err := db.Open(ctx); err != nil {
				return spec.DatabaseAnswer{Refused: spec.RefusalOf(err)}
			}
			return spec.DatabaseAnswer{}
		}})
	compact := spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: "Compact"}
	for _, name := range []string{"fleet-", "acme", "../machine"} {
		if a, err := c.To(name)(t.Context(), compact); err == nil && a.Refused == nil {
			t.Errorf("an order for %q was taken", name)
		}
	}
	if a, err := c.To("fleet-acme")(t.Context(), compact); err != nil || a.Refused != nil {
		t.Fatalf("an order for fleet-acme: %+v, %v", a.Refused, err)
	}
	if got := <-names; got != "fleet-acme" || len(names) != 0 || o.opened["fleet-acme"] != 1 || len(o.opened) != 1 {
		t.Errorf("the upkeep was asked of %q and %d more, and %v were opened, want fleet-acme alone", got, len(names), o.opened)
	}
}
