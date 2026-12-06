package prune

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What it costs when this fails: the disk fills and nothing says which
// agent holds it (#3481).
func TestMeasureSizesScratchAndTmpByAgentBiggestFirst(t *testing.T) {
	t.Parallel()
	agents := filepath.Join(t.TempDir(), "agents")
	write(t, filepath.Join(agents, "builder", "scratch", "run", "big"), strings.Repeat("x", 1<<20), now)
	write(t, filepath.Join(agents, "builder", "tmp", "t.log"), "log", now)
	write(t, filepath.Join(agents, "hub", "scratch", "note"), "n", now)
	write(t, filepath.Join(agents, "hub", "session.json"), strings.Repeat("x", 4<<20), now)

	got, err := Measure(agents, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Agent != "builder" || got[0].AtLeast || got[0].Bytes < 1<<20 || got[1].Bytes >= 1<<20 {
		t.Fatalf("Measure = %+v, want builder first with scratch and tmp alone counted", got)
	}
	var names []string
	for _, p := range got[0].Largest {
		names = append(names, p.Name)
	}
	if want := []string{"scratch/run", "tmp/t.log"}; !slices.Equal(names, want) {
		t.Errorf("largest = %v, want %v", names, want)
	}

	capped, err := Measure(agents, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range capped {
		if h.Agent == "builder" && !h.AtLeast {
			t.Errorf("past the cap builder reads %+v, want at least", h)
		}
	}
}

// What it costs when this fails: a live roster agent's TMPDIR grows for
// ever (#3481).
func TestPlanTakesARosterAgentsOldTmp(t *testing.T) {
	t.Parallel()
	agents := filepath.Join(t.TempDir(), "agents")
	write(t, filepath.Join(agents, "builder", "tmp", "old.log"), "log", now.Add(-10*24*time.Hour))
	items, err := Plan(t.Context(), options(agents))
	if err != nil {
		t.Fatal(err)
	}
	if it := byPath(agents, items)[filepath.Join("builder", "tmp", "old.log")]; !it.Delete {
		t.Errorf("builder's old tmp file: %+v, want deleted", it)
	}
}
