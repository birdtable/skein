package perf

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The figure of the rows a screen shows counts each value written since the
// window began, whichever of a row's it is, and silent.json's own limit is
// red on one. Values written before it are none, and a fleet with an agent no
// round has told of is unread, which the limit is red on too.
//
// What it costs when this fails: the loop writes every agent's row each
// round, the table gains no row by it, and the quiet run stays green while
// every open screen is told of a change that is none.
func TestAShownValueWrittenInAQuietWindowIsRed(t *testing.T) {
	t.Parallel()
	limits, err := ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	limits = SilentLimits{SilentRows: {ShownTable: limits[SilentRows][ShownTable]}}
	since := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	const took = 10 * time.Minute
	quiet := func() []spec.AgentShown {
		before := since.Add(-time.Second)
		row := func(agent string) spec.AgentShown {
			return spec.AgentShown{Agent: agent, State: &spec.ShownState{State: "idle", At: before}, Context: &spec.ShownContext{At: before},
				Work: &spec.ShownWork{At: before}, Need: &spec.ShownNeed{At: before}, Pane: &spec.ShownPane{At: before}}
		}
		return []spec.AgentShown{row("builder-1"), row("builder-2")}
	}
	inside := since.Add(time.Minute)
	for _, c := range []struct {
		name  string
		write func(rows []spec.AgentShown)
		value float64
		red   string // what the limit's one line says, "" for none
	}{
		{"nothing", func([]spec.AgentShown) {}, 0, ""},
		{"a state", func(r []spec.AgentShown) { r[0].State.At = inside }, 6, "over its limit of 0"},
		{"a context", func(r []spec.AgentShown) { r[0].Context.At = inside }, 6, "over its limit of 0"},
		{"unsaved work", func(r []spec.AgentShown) { r[1].Work.At = inside }, 6, "over its limit of 0"},
		{"a need", func(r []spec.AgentShown) { r[1].Need.At = inside }, 6, "over its limit of 0"},
		{"a pane, as the window began", func(r []spec.AgentShown) { r[1].Pane.At = since }, 6, "over its limit of 0"},
		{"two agents' states", func(r []spec.AgentShown) { r[0].State.At, r[1].State.At = inside, inside }, 12, "over its limit of 0"},
		{"an agent no round told of", func(r []spec.AgentShown) { r[1] = spec.AgentShown{Agent: "builder-2"} }, 0, "no row says what builder-2 does"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rows := quiet()
			c.write(rows)
			f := ShownFigure(rows, []string{"builder-1", "builder-2"}, since, took)
			if f.Value != c.value {
				t.Errorf("%+v, want %v an hour", f, c.value)
			}
			got := CheckSilent([]Figure{f}, limits)
			if c.red == "" && len(got) != 0 || c.red != "" && (len(got) != 1 || !strings.Contains(got[0], c.red)) {
				t.Errorf("the limit says %q, want a line with %q", got, c.red)
			}
		})
	}
	if f := ShownFigure(quiet(), nil, since, 0); f.Read || f.Unread == "" {
		t.Errorf("a window of no time: %+v, want it unread with why", f)
	}
}

// Every value a row holds is counted: each field of spec.AgentShown that has
// a time of its own is one writtenAt reads.
//
// What it costs when this fails: a value added to the row is written each
// round, and the figure that says none is written does not know of it.
func TestEachValueOfAShownRowIsCounted(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	var s spec.AgentShown
	values := 0
	for _, v := range reflect.ValueOf(&s).Elem().Fields() {
		if v.Kind() != reflect.Pointer {
			continue
		}
		v.Set(reflect.New(v.Type().Elem()))
		v.Elem().FieldByName("At").Set(reflect.ValueOf(at))
		values++
	}
	if got := writtenAt(s); values == 0 || len(got) != values {
		t.Errorf("%d times counted of a row of %d values", len(got), values)
	}
}

// The figure stands in the place of its table's count of rows, which is 0
// whatever the loop writes, and the other tables keep theirs.
//
// What it costs when this fails: the table has two figures, and the one that
// can't move is the one the limit reads.
func TestTheShownFigureTakesItsTablesPlace(t *testing.T) {
	t.Parallel()
	shown := Figure{Name: SilentRows, Of: ShownTable, Value: 6, Read: true}
	got := WithShown(RowFigures(map[string]int64{ShownTable: 9, "events": 1}, map[string]int64{ShownTable: 9, "events": 1}, time.Minute), shown)
	if len(got) != 2 || got[0].Of != "events" || got[1] != shown {
		t.Errorf("%+v, want the events' figure and %+v", got, shown)
	}
}

// Each value the figure counts is named with its agent, its time in the window
// and what it says, the earliest first, and one written before is left out.
//
// What it costs when this fails: a red hosted run gives a count and nothing to
// find the writer by.
func TestEachShownWriteIsNamed(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	got := ShownWrites([]spec.AgentShown{
		{Agent: "builder-1", State: &spec.ShownState{State: "idle", At: since.Add(time.Minute)}, Need: &spec.ShownNeed{At: since.Add(-time.Second)}},
		{Agent: "builder-2", Pane: &spec.ShownPane{Pane: spec.PaneHeld, At: since.Add(time.Second)}},
	}, since)
	want := []string{
		`builder-2's pane at +1s: {"pane":"held","at":"2026-12-31T12:00:01Z"}`,
		`builder-1's state at +1m0s: {"state":"idle","at":"2026-12-31T12:01:00Z"}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
