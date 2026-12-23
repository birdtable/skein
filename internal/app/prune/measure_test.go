package prune

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: the disk fills and nothing says which
// agent holds it.
func TestMeasureSizesScratchAndTmpByAgentBiggestFirst(t *testing.T) {
	t.Parallel()
	agents := filepath.Join(t.TempDir(), "agents")
	write(t, filepath.Join(agents, "builder", "scratch", "run", "big"), strings.Repeat("x", 1<<20), now)
	write(t, filepath.Join(agents, "builder", "tmp", "t.log"), "log", now)
	write(t, filepath.Join(agents, "hub", "scratch", "note"), "n", now)
	write(t, filepath.Join(agents, "hub", "session.json"), strings.Repeat("x", 4<<20), now)

	got, err := Measure(t.Context(), agents, 1000)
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

	capped, err := Measure(t.Context(), agents, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range capped {
		if h.Agent == "builder" && !h.AtLeast {
			t.Errorf("past the cap builder reads %+v, want at least", h)
		}
	}
}

// Each agent whose scratch and tmp hold more than a limit is warned of, by its bytes and
// by its files and folders, from the walk that sizes them; one at the limit is not, and
// no limit warns of none.
//
// What it costs when this fails: one agent fills the disk, and the limit a person set for
// it says nothing.
func TestAnAgentPastAScratchLimitIsWarnedOf(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	agents := filepath.Join(d.State, "acme", "agents")
	write(t, filepath.Join(agents, "builder-2", "scratch", "run", "big"), strings.Repeat("x", 1<<20), now)
	write(t, filepath.Join(agents, "builder-2", "tmp", "t.log"), "log", now)
	write(t, filepath.Join(agents, "hub", "scratch", "note"), "n", now)
	for name, c := range map[string]struct {
		past Past
		want []string // each warning's start
	}{
		"no limit":        {Past{}, nil},
		"at the files":    {Past{Bytes: 4 << 20, Files: 3}, nil}, // the folder run, big and t.log
		"past the files":  {Past{Files: 2}, []string{"builder-2's scratch and tmp hold more than 2 files and folders ([guards] scratch_warn_files)"}},
		"past the bytes":  {Past{Bytes: 512 << 10}, []string{"builder-2's scratch and tmp hold 1.0 MiB, past 512 KiB ([guards] scratch_warn_bytes)"}},
		"every limit set": {Past{Bytes: 4 << 20, Files: 200_000}, nil},
	} {
		lines, got := SaidPast(spec.DiskReading{Unread: "not asked"}, nil, nil, Agents{Dirs: d, Project: "acme", Now: now}, c.past)
		if !slices.Equal(got, c.want) || len(lines) != 4 {
			t.Errorf("%s: warned %q beside %d lines, want %q beside 4", name, got, len(lines), c.want)
		}
	}
	for files, want := range map[int64]int{0: diskEntries, 5: diskEntries, 200_000: 200_001} {
		if got := (Past{Files: files}).entries(); got != want {
			t.Errorf("a limit of %d files walks %d entries, want %d", files, got, want)
		}
	}
}

// What it costs when this fails: a live roster agent's TMPDIR grows for
// ever.
func TestPlanTakesARosterAgentsOldTmp(t *testing.T) {
	t.Parallel()
	agents := filepath.Join(t.TempDir(), "agents")
	write(t, filepath.Join(agents, "builder", "tmp", "old.log"), "log", now.Add(-10*24*time.Hour))
	items, err := Plan(t.Context(), options(agents))
	if err != nil {
		t.Fatal(err)
	}
	if it := byPath(agents, items)["builder/tmp/old.log"]; !it.Delete {
		t.Errorf("builder's old tmp file: %+v, want deleted", it)
	}
}
