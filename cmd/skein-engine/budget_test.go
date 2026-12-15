//go:build cgo

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Test: the Engine's memory follows the fleets in use. Twenty fleets'
// databases open, through the Engine's own opener, and eighteen go unused
// past the idle time: the idle close leaves two open, each held to a
// fleet's bound (spec.DefaultFleetDatabaseMemory, with no machine file), and
// what DuckDB says each holds is under it. With no idle close the twenty
// stay open, a bound each.
//
// What it costs when this fails: the Engine holds every fleet's database it
// ever opened, a bound each, on a machine of twenty fleets twenty bounds
// for the fleets alone, or a database holds more than its bound.
func TestTwentyFleetsStayUnderTheBudget(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	f := process.NewFleets(now)
	f.Opens(ctx, databases{dirs: paths.Dirs{State: filepath.Join(dir, "state")}})
	t.Cleanup(func() {
		for _, fl := range f.Owned() {
			if _, err := f.LetGo(fl.Name); err != nil {
				t.Error(err)
			}
		}
	})
	type memory interface {
		Memory(ctx context.Context) (string, int64, error)
	}
	held := map[string]memory{}
	for i := range 20 {
		name := fmt.Sprintf("fleet%02d", i+1)
		if _, err := f.Own(spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatal(err)
		}
		rows, err := f.Rows(context.Background(), name)
		if err != nil {
			t.Fatal(err)
		}
		m, ok := rows.(memory)
		if !ok {
			t.Fatalf("%s's database says nothing of its memory", name)
		}
		if _, _, err := m.Memory(ctx); err != nil {
			t.Fatalf("%s's memory: %v", name, err)
		}
		held[name] = m
	}
	mu.Lock()
	at = at.Add(11 * time.Minute)
	mu.Unlock()
	inUse := []string{"fleet01", "fleet02"}
	for _, name := range inUse {
		if _, err := f.Rows(context.Background(), name); err != nil {
			t.Fatal(err)
		}
	}
	f.CloseIdle(now(), 10*time.Minute, func(string, ...any) {})
	const fleetBound = spec.DefaultFleetDatabaseMemory
	var open []string
	var bounds, used int64
	for i := range 20 {
		name := fmt.Sprintf("fleet%02d", i+1)
		limit, bytes, err := held[name].Memory(ctx)
		if err != nil {
			continue // closed
		}
		b := mebibytes(t, limit)
		if b != fleetBound {
			t.Errorf("%s's memory_limit is %s, want %d MiB", name, limit, fleetBound>>20)
		}
		if bytes > b {
			t.Errorf("%s holds %d bytes, over its bound of %s", name, bytes, limit)
		}
		open = append(open, name)
		bounds += b
		used += bytes
	}
	if budget := int64(len(inUse)) * fleetBound; len(open) != len(inUse) || bounds > budget || used > budget {
		t.Errorf("open %q, their bounds %d MiB and DuckDB's count %d bytes; want %q, the budget %d MiB", open, bounds>>20, used, inUse, budget>>20)
	}
}

// mebibytes is DuckDB's memory_limit, such as "256.0 MiB", in bytes.
func mebibytes(t *testing.T, limit string) int64 {
	t.Helper()
	n, unit, ok := strings.Cut(limit, " ")
	v, err := strconv.ParseFloat(n, 64)
	if !ok || err != nil {
		t.Fatalf("memory_limit %q is not a size", limit)
	}
	switch unit {
	case "MiB":
		return int64(v * (1 << 20))
	case "GiB":
		return int64(v * (1 << 30))
	}
	t.Fatalf("memory_limit %q is in %s, not MiB or GiB", limit, unit)
	return 0
}
