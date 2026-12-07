package runrecord

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A-28. What a run typed and each change it printed reach the run log
// through the binary's shapes: a GitHub Action's ghs_ token, which skein's
// own patterns once marked github-pat, is masked under gitleaks' id in both.
//
// What it costs when this fails: a token typed on a command line or printed
// in a change sits in the run log in full.
func TestARunRecordMasksATokenThroughTheShapes(t *testing.T) {
	t.Parallel()
	token := "gh" + "s_" + strings.Repeat("A", 36) // built here, so no scanner finds a token in the source
	kept := &records{}
	j := Open(kept, []string{"skein", "stop", "builder-2", "--apply", "--note=" + token})
	j.Change("close builder-2  " + token)
	if err := j.Finish(0, "done", "builder-2 stood down"); err != nil {
		t.Fatal(err)
	}
	runs := kept.Runs
	if len(runs) != 1 {
		t.Fatalf("%d runs", len(runs))
	}
	argv, changes := strings.Join(runs[0].Argv, " "), strings.Join(runs[0].Changes, " ")
	const mark = "[redacted: github-app-token]"
	if strings.Contains(argv+changes, token) || !strings.Contains(argv, mark) || !strings.Contains(changes, mark) {
		t.Errorf("argv %q, changes %q: want the token masked as %s in both", argv, changes, mark)
	}
}

// A run that changes nothing begins no record; one whose record cannot be
// begun asks once, keeps going and says why at its end.
//
// What it costs when this fails: every dry run leaves a record, or a run
// ends as if its record had been kept.
func TestARunRecordThatCannotBeBegunIsSaidAtTheEnd(t *testing.T) {
	t.Parallel()
	quiet := &records{}
	if err := Open(quiet, []string{"skein", "up"}).Finish(0, "done", ""); err != nil || len(quiet.Runs) != 0 {
		t.Errorf("a run that changed nothing: %d runs, %v", len(quiet.Runs), err)
	}
	down := errors.New("down")
	kept := &records{Err: down}
	j := Open(kept, []string{"skein", "up", "--apply"})
	j.Change("start builder-1")
	kept.Err = nil
	j.Change("start builder-2")
	if err := j.Finish(0, "done", ""); !errors.Is(err, down) || len(kept.Runs) != 0 {
		t.Errorf("a record that could not be begun: %d runs, %v", len(kept.Runs), err)
	}
}

// records holds the runs begun in it, in memory. Err refuses every
// Begin, as a store that cannot be reached does.
type records struct {
	Err  error
	Runs []*held
}

// A held is one record as records holds it.
type held struct {
	Argv, Changes    []string
	Fields           map[string]any
	Done             bool
	Code             int
	Outcome, Summary string
}

// Begin implements spec.RunRecords.
func (r *records) Begin(argv []string) (spec.RunRecord, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	run := &held{Argv: argv, Fields: map[string]any{}}
	r.Runs = append(r.Runs, run)
	return run, nil
}

// Change implements spec.RunRecord.
func (r *held) Change(line string) { r.Changes = append(r.Changes, line) }

// Set implements spec.RunRecord.
func (r *held) Set(field string, v any) { r.Fields[field] = v }

// Finish implements spec.RunRecord.
func (r *held) Finish(code int, outcome, summary string) error {
	r.Done, r.Code, r.Outcome, r.Summary = true, code, outcome, summary
	return nil
}
