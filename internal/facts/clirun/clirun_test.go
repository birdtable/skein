package clirun

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engine takes events while up, one row to an id.
type engine struct {
	up    bool
	calls int
	rows  []spec.SpoolEvent
	ids   map[string]bool
}

func (e *engine) PutMachineEvents(_ context.Context, events []spec.SpoolEvent) error {
	e.calls++
	if !e.up {
		return spec.ErrEngineDown
	}
	for _, ev := range events {
		if !e.ids[ev.ID] {
			e.ids[ev.ID] = true
			e.rows = append(e.rows, ev)
		}
	}
	return nil
}

func begin(t *testing.T, e *engine, argv []string) spec.RunRecord {
	t.Helper()
	rec, err := records{to: e}.Begin(argv)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// A run's record is events of the machine, sent as they happen: the start,
// each change and the end, each naming the run and no fleet, none with more
// data than a row holds.
//
// What it costs when this fails: a change a command made is in no record, or
// one long line has the whole record refused.
func TestARunIsRowsSentAsTheyHappen(t *testing.T) {
	t.Parallel()
	e := &engine{up: true, ids: map[string]bool{}}
	rec := begin(t, e, []string{"skein", "up", "--apply", strings.Repeat("a", 3*maxData)})
	if len(e.rows) != 1 {
		t.Fatalf("%d rows once begun, want the start", len(e.rows))
	}
	rec.Change(strings.Repeat("é\x01", maxData))
	if len(e.rows) != 2 {
		t.Fatalf("%d rows after a change, want 2", len(e.rows))
	}
	rec.Set("changes_not_kept", 3)
	if err := rec.Finish(1, "failed", "could not start builder-2"); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, ev := range e.rows {
		kinds = append(kinds, ev.Kind)
		b, err := json.Marshal(ev.Data)
		if err != nil || len(b) > maxData {
			t.Errorf("%s holds %d bytes of data (%v)", ev.Kind, len(b), err)
		}
		if ev.Src != Src || ev.Project != "" || ev.RunID != "" || ev.ID == "" || ev.TS.IsZero() || ev.Data["run"] != e.rows[0].Data["run"] {
			t.Errorf("%s: %+v", ev.Kind, ev)
		}
	}
	if got := strings.Join(kinds, " "); got != Started+" "+Changed+" "+Ended {
		t.Fatalf("kinds %s", got)
	}
	if line, ok := e.rows[1].Data["line"].(string); !ok || len(line) < maxData/4 || e.rows[1].Data["cut"] != true {
		t.Errorf("a long line was kept as %d bytes, cut %v", len(line), e.rows[1].Data["cut"])
	}
	end := e.rows[2].Data
	if end["exit"] != 1 || end["word"] != "failed" || end["what"] != "could not start builder-2" || end["changes_not_kept"] != 3 {
		t.Errorf("the end: %v", end)
	}
}

// While no engine takes the rows, a run asks it once, holds them, and sends
// them all at its end: `engine start` has an engine only by then. With none
// at the end either, Finish says so.
//
// What it costs when this fails: every change of a run waits on an engine
// that is down, or the run that starts the engine is never recorded.
func TestRowsNotTakenAreSentAgainAtTheEnd(t *testing.T) {
	t.Parallel()
	e := &engine{ids: map[string]bool{}}
	rec := begin(t, e, []string{"skein", "engine", "start", "--apply"})
	rec.Change("start skein-engine")
	rec.Change("own acme")
	if e.calls != 1 {
		t.Errorf("an engine that is down was asked %d times before the end", e.calls)
	}
	e.up = true
	if err := rec.Finish(0, "done", "started"); err != nil || len(e.rows) != 4 {
		t.Errorf("%d rows at the end (%v), want 4", len(e.rows), err)
	}

	down := &engine{ids: map[string]bool{}}
	rec = begin(t, down, []string{"skein", "park", "builder-2", "--apply"})
	rec.Change("park builder-2")
	if err := rec.Finish(0, "done", "parked"); err == nil || down.calls != 2 {
		t.Errorf("with no engine, Finish gave %v after %d calls", err, down.calls)
	}
}

// A run whose Engine is gone by its end, as `engine stop`'s is, is kept in the
// state folder and sent by the next run that finds the Engine up, whole: the
// stop records whole, and says nothing of a record that was not.
//
// What it costs when this fails: a clean `engine stop` warns that it was not
// recorded whole, or its end is in no record.
func TestARunTheEngineWentDownOnIsKeptAndSentByTheNext(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	e := &engine{up: true, ids: map[string]bool{}}
	stop, err := records{to: e, state: state}.Begin([]string{"skein", "engine", "stop", "--apply"})
	if err != nil {
		t.Fatal(err)
	}
	stop.Change("stop the Engine")
	e.up = false // the Engine ends as it stops
	if err := stop.Finish(0, "done", "the Engine is stopped"); err != nil {
		t.Fatalf("a clean stop's record: %v", err)
	}
	if len(e.rows) != 2 {
		t.Fatalf("%d rows while the Engine was up, want the start and the change", len(e.rows))
	}
	e.up = true
	next, err := records{to: e, state: state}.Begin([]string{"skein", "engine", "start", "--apply"})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Finish(0, "done", "started"); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, ev := range e.rows {
		kinds = append(kinds, ev.Kind)
	}
	if got := strings.Join(kinds, " "); got != Started+" "+Changed+" "+Started+" "+Ended+" "+Ended {
		t.Fatalf("kinds %s", got)
	}
	if left, _ := os.ReadDir(filepath.Join(state, keptFolder)); len(left) != 0 {
		t.Errorf("%d records still kept after they were sent", len(left))
	}
}

// A run that is not the Engine's stop, with no Engine at its end, keeps its
// record the same way and says so: the record is behind, and the next run
// with the Engine up sends it.
//
// What it costs when this fails: a status that is behind says nothing why, or
// a record that was kept is lost.
func TestARunWithNoEngineKeepsItsRecordAndSaysSo(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	e := &engine{ids: map[string]bool{}}
	rec, err := records{to: e, state: state}.Begin([]string{"skein", "park", "builder-2", "--apply"})
	if err != nil {
		t.Fatal(err)
	}
	err = rec.Finish(0, "done", "parked")
	if err == nil || !strings.Contains(err.Error(), "kept") || !errors.Is(err, spec.ErrEngineDown) {
		t.Fatalf("Finish gave %v, want the kept record and the Engine that is down", err)
	}
	if kept, _ := os.ReadDir(filepath.Join(state, keptFolder)); len(kept) != 1 {
		t.Errorf("%d records kept, want 1", len(kept))
	}
}

// The flags every command takes leave `engine stop` read as itself.
func TestAnEngineStopIsReadAsItselfWithAFlagBeforeIt(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{
		{"skein", "engine", "stop"},
		{"skein", "--fleet", "acme", "engine", "stop"},
		{"skein", "--json", "engine", "-q", "stop"},
	} {
		if !stopsEngine(argv) {
			t.Errorf("%q is not read as an engine stop", argv)
		}
	}
}
