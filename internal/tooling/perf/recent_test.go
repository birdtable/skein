//go:build cgo

package perf

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A day in the window is each agent's Recent events inside the 24 h before
// the run, oldest first, at a live fleet's weight: about 105 bytes of field
// JSON an event, tool.before, tool.after and forge.call three in four. Its
// rows go into a fleet's database written before it.
//
// What it costs when this fails: the budget run's round reads a window
// with no event in it, as the history's days, dated from Epoch, are, and
// the worker's heap after its rounds measures nothing a live fleet keeps.
func TestADayInTheWindowIsALiveFleetsDay(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC)
	s := FleetDB{Agents: 3, Recent: 2000, Seed: 1}
	day := recentDay(rand.New(rand.NewPCG(1, 4984)), s, 1, now) //nolint:gosec // a made-up fleet
	fields, heavy := 0, 0
	for i, e := range day {
		if e.TS.Before(now.Add(-24*time.Hour)) || e.TS.After(now) || i > 0 && e.TS.Before(day[i-1].TS) || e.Agent != agentName(1) {
			t.Fatalf("row %d: %+v is not agent-001's, in order, in the 24 h before %s", i, e, now)
		}
		b, _ := json.Marshal(e.Data)
		fields += len(b)
		if e.Kind == "tool.before" || e.Kind == "tool.after" || e.Kind == "forge.call" {
			heavy++
		}
	}
	if mean := fields / len(day); mean < 80 || mean > 140 {
		t.Errorf("the rows' field JSON is %d bytes an event, want about 105", mean)
	}
	if share := heavy * 100 / len(day); share < 70 || share > 82 {
		t.Errorf("tool.before, tool.after and forge.call are %d%% of the day, want about 77%%", share)
	}
	db, err := WriteFleetDB(t.Context(), isolate.TempDir(t), FleetDB{Agents: 3, Days: 1, Events: 4, PayloadEvery: 4, PayloadBytes: 64, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	s.Recent = 50
	if n, err := AppendRecentEvents(t.Context(), db.Path, s, now); err != nil || n != 150 {
		t.Errorf("appended %d events, %v; want 150", n, err)
	}
}
