package process_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-socket/dial"

	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// announcing is an opener whose databases hand what Announce was given to tells.
type announcing struct{ tells chan func([]spec.Moved) }

func (a announcing) Open(context.Context, string) (io.Closer, error) { return a, nil }

func (announcing) Close() error { return nil }

func (a announcing) Announce(tell func([]spec.Moved)) { a.tells <- tell }

// A follower of its stream is told what an opened database's writer commits,
// with the fleet it is of, and a stop ends the stream.
//
// What it costs when this fails: no client hears of a change, or a page left
// open keeps skein-database from stopping.
func TestItsStreamSaysWhatAnOpenedDatabaseCommits(t *testing.T) {
	t.Parallel()
	dbs := announcing{tells: make(chan func([]spec.Moved), 1)}
	o := serve(t, process.Config{Databases: dbs, Waiting: func() (int, error) { return 0, nil }, Rest: hang})
	path, err := os.ReadFile(filepath.Join(o.config.State, spec.DatabaseSocketFolder, spec.DatabaseSocketRecord))
	if err != nil {
		t.Fatal(err)
	}
	client, err := dial.Client(strings.TrimSpace(string(path)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	ctx, cancel := context.WithTimeout(t.Context(), hang)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://skein-database"+spec.DatabaseStreamPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	lines := json.NewDecoder(resp.Body)
	var open spec.DatabaseStreamOpen
	if err := lines.Decode(&open); err != nil {
		t.Fatal(err)
	}
	if err := o.Open(ctx, "fleet-acme"); err != nil {
		t.Fatal(err)
	}
	(<-dbs.tells)([]spec.Moved{{Table: spec.MovedEvents, Agent: "hub"}})
	var m spec.Moved
	if err := lines.Decode(&m); err != nil {
		t.Fatal(err)
	}
	if m.Project != "acme" || m.Table != spec.MovedEvents || m.Agent != "hub" || m.Cursor.Seq != 1 {
		t.Errorf("the move is %+v", m)
	}
	o.stop()
	// A stream the server cut would end in the middle of its body.
	if err := lines.Decode(&m); !errors.Is(err, io.EOF) {
		t.Errorf("after a stop the stream came to %v, %+v, want its end", err, m)
	}
}
