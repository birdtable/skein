package perf

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"
)

// A table's rows an hour is what it gained over the window, scaled: ten
// rows in ten minutes is sixty an hour, named by its table; a table that
// lost rows gained none; a table either read holds is a figure; a window
// that took no time leaves the figure unread, never 0.
//
// What it costs when this fails: a table's writes are scaled wrong, and a
// limit set on an hour's rows holds a tenth of what it says or ten times.
func TestRowsAnHourAreWhatATableGainedScaledFromTheWindow(t *testing.T) {
	t.Parallel()
	got := RowFigures(map[string]int64{"events": 100, "watch": 5, "pruned": 50}, map[string]int64{"events": 100, "watch": 15, "pruned": 20, "new": 3}, 10*time.Minute)
	want := map[string]float64{"events": 0, "watch": 60, "pruned": 0, "new": 18}
	if len(got) != len(want) {
		t.Fatalf("figures %+v, want one for each of %v", got, want)
	}
	for _, f := range got {
		if v, ok := want[f.Of]; !ok || f.Name != SilentRows || !f.Read || f.Value != v {
			t.Errorf("%+v, want %s read at %v an hour", f, f.Of, v)
		}
	}
	if f := RowFigures(nil, nil, 0); len(f) != 1 || f[0].Read || f[0].Unread == "" {
		t.Errorf("a window of no time: %+v, want the fleet's figure unread with why", f)
	}
}

// The rows' control: the same sampler reads a fake fleet that writes
// nothing, and one that plants a `watch` row each round and a row each tick,
// and the limits red the planted tables alone, each named in its line.
//
// What it costs when this fails: a fleet that writes a row a round while
// nothing happens passes the drain, and a database grows all night unseen.
func TestEachRowsFigureRedsItsPlantedRegression(t *testing.T) {
	t.Parallel()
	const window = 120 * time.Millisecond
	quiet := &fakeRows{counts: map[string]int64{"events": 10, "watch": 2, "ticks": 0}}
	planted := &fakeRows{counts: map[string]int64{"events": 10, "watch": 2, "ticks": 0}, plant: func(c map[string]int64) {
		c["watch"] += 3 // a row for each failed round
		c["ticks"] += 1 // a row for each tick
	}}
	limit := func(v float64) SilentLimit { return SilentLimit{Limit: &v} }
	limits := SilentLimits{SilentRows: {"watch": limit(0), anyTable: limit(0)}} // "ticks" and "events" have no limit of their own
	for _, c := range []struct {
		name string
		from *fakeRows
		red  []string
	}{
		{"a quiet fleet", quiet, nil},
		{"a watch row a round and a row a tick", planted, []string{"watch rows_per_hour: ", "ticks rows_per_hour: "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			figs, err := SampleRows(ctx, c.from.read, window)
			if err != nil {
				t.Fatal(err)
			}
			got := CheckSilent(figs, limits)
			if len(got) != len(c.red) {
				t.Fatalf("%q, want a line for each of %v", got, c.red)
			}
			for _, prefix := range c.red {
				if !strings.Contains(strings.Join(got, "\n"), prefix) {
					t.Errorf("%q, want a line for %s", got, prefix)
				}
			}
		})
	}
}

// A read that fails at the window's start is an error, and at its end
// leaves the fleet's figure unread, with why, which a limit on it breaks.
//
// What it costs when this fails: a database that could not be read passes
// the rows' budget as 0.
func TestARowsReadThatFailsIsUnreadNeverZero(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	if _, err := SampleRows(ctx, func(context.Context) (map[string]int64, error) { return nil, errors.New("closed") }, time.Millisecond); err == nil {
		t.Error("a first read that failed gave figures")
	}
	reads := 0
	figs, err := SampleRows(ctx, func(context.Context) (map[string]int64, error) {
		reads++
		if reads > 1 {
			return nil, errors.New("closed")
		}
		return map[string]int64{"events": 1}, nil
	}, time.Millisecond)
	if err != nil || len(figs) != 1 || figs[0].Read || figs[0].Of != "fleet" {
		t.Fatalf("%+v, %v, want the fleet's figure unread", figs, err)
	}
	one := 1.0
	if got := CheckSilent(figs, SilentLimits{SilentRows: {"fleet": {Limit: &one}}}); len(got) != 1 || !strings.Contains(got[0], unreadCell) {
		t.Errorf("%q, want the unread figure to break its limit", got)
	}
}

// fakeRows is a fleet's table counts, which plant, where set, moves on each
// read after the first.
type fakeRows struct {
	mu     sync.Mutex
	counts map[string]int64
	plant  func(map[string]int64)
	reads  int
}

func (f *fakeRows) read(context.Context) (map[string]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reads++; f.reads > 1 && f.plant != nil {
		f.plant(f.counts)
	}
	out := make(map[string]int64, len(f.counts))
	maps.Copy(out, f.counts)
	return out, nil
}

// A window that began with a restart gains the restart's rows too: the net
// figure takes the cold start's off, and a table that gained fewer than the
// cold start did is unread, never 0.
func TestRowsNetOfTheColdStartAreUnreadWhenTheyGoBelowIt(t *testing.T) {
	t.Parallel()
	got := RowFiguresNet(
		map[string]int64{"ledger": 10, "events": 10, "steps": 10},
		map[string]int64{"ledger": 17, "events": 12, "steps": 10},
		map[string]int64{"ledger": 5, "events": 5, "steps": 0},
		10*time.Minute)
	want := map[string]struct {
		read  bool
		value float64
	}{"events": {false, 0}, "ledger": {true, 12}, "steps": {true, 0}}
	for _, f := range got {
		w := want[f.Of]
		if f.Read != w.read || (f.Read && f.Value != w.value) || (!f.Read && f.Unread == "") {
			t.Errorf("%s: %+v, want read=%v value %v", f.Of, f, w.read, w.value)
		}
	}
	if f := RowFiguresNet(nil, nil, nil, 0); len(f) != 1 || f[0].Read || f[0].Unread == "" {
		t.Errorf("a window of no time: %+v, want the fleet's figure unread", f)
	}
}
