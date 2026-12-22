//go:build cgo

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestTheHelperRunsOnlyWhenRerun is the child of the test below, and passes
// at once in any other run: it commits a fact to acme's database under the
// folder it is given, and ends itself with the database open.
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) {
	t.Parallel()
	args, ok := testkit.Helper()
	if !ok {
		return
	}
	root := args[0]
	db, err := databases{dirs: paths.Dirs{Home: root, State: root, Config: root}}.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	w := db.(*store.Writer) //nolint:forcetypeassert // the cgo build opens a fleet through its writer
	if err := w.Put(t.Context(), []spec.Fact{{Entity: "hub", Field: "state", Value: "idle", Source: "hooks",
		At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}}, "hooks", "1"); err != nil {
		t.Fatal(err)
	}
	fmt.Println("committed") //nolint:forbidigo // the child's own output, which the parent reads
	endNow()
}

// An Engine that ends with a database open is gone at once, and the next one
// opens that database with every committed row.
//
// What it costs when this fails: the Engine that gives up on a close stays,
// or what it had committed is lost.
func TestAnEngineEndedWithADatabaseOpenLeavesEveryCommittedRow(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	code, out, err := testkit.Rerun(ctx, 1<<20, root)
	if code == 0 || !strings.Contains(string(out), "committed") {
		t.Fatalf("the child: code %d, %v, %q: want it killed after it committed", code, err, out)
	}
	b := databases{dirs: paths.Dirs{Home: root, State: root, Config: root}}
	db, err := b.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatalf("the database it left does not open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	got, err := db.(*store.Writer).Query(t.Context(), spec.ViewFacts, nil, spec.Page{}) //nolint:forcetypeassert // as above
	if err != nil || len(got.Rows) != 1 {
		t.Errorf("the facts: %v (%v), want the one committed", got.Rows, err)
	}
}
