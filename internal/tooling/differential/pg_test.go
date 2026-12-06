//go:build differential

package differential

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/jackc/pgx/v5"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestMain keeps the run's environment out of the tests and out of
// PostgreSQL, a child: only make's switches pass, and the tests have a HOME
// of their own.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// repoCache is the clone's cache, from this package's folder.
func repoCache(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return CacheDir(root)
}

// The helper starts PostgreSQL 18 from the cache, answers SELECT version(),
// and stops. With an empty cache it refuses, naming scripts/pg-cache; and
// with the clone's cache empty the test fails saying so, never skips, so a
// gate that runs it is never green over a test that did not run.
//
// What it costs when this fails: the differential test reads a PostgreSQL
// that is not 18, downloads one in a gate, or passes having run nothing.
func TestPostgresStarts(t *testing.T) {
	_, err := Start(isolate.TempDir(t), isolate.TempDir(t))
	if !errors.Is(err, ErrNoCache) || !strings.Contains(err.Error(), "scripts/pg-cache") {
		t.Errorf("an empty cache started with %v, want a refusal naming scripts/pg-cache", err)
	}

	cache := repoCache(t)
	if _, err := Archive(cache); err != nil {
		t.Fatal(err) // it names scripts/pg-cache: the clone's cache is empty
	}
	s, err := Start(cache, isolate.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			_ = s.Stop()
		}
	})
	conn, err := pgx.Connect(t.Context(), s.URL)
	if err != nil {
		t.Fatal(err)
	}
	var v string
	err = conn.QueryRow(t.Context(), "SELECT version()").Scan(&v)
	_ = conn.Close(context.WithoutCancel(t.Context()))
	if err != nil || !strings.HasPrefix(v, "PostgreSQL 18.") {
		t.Errorf("SELECT version() is %q (%v), want PostgreSQL 18", v, err)
	}
	if err := s.Stop(); err != nil {
		t.Error(err)
	}
	stopped = true
}
