package fake

import "github.com/birdtable/skein/internal/kernel/spec"

// RunRecords holds the runs begun in it, in memory. Err refuses every
// Begin, as a store that cannot be reached does.
type RunRecords struct {
	Err  error
	Runs []*Run
}

// A Run is one record as RunRecords holds it.
type Run struct {
	Argv, Changes    []string
	Fields           map[string]any
	Done             bool
	Code             int
	Outcome, Summary string
}

// Begin implements spec.RunRecords.
func (r *RunRecords) Begin(argv []string) (spec.RunRecord, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	run := &Run{Argv: argv, Fields: map[string]any{}}
	r.Runs = append(r.Runs, run)
	return run, nil
}

// Where implements spec.RunRecords.
func (r *RunRecords) Where() string { return "in memory" }

// Change implements spec.RunRecord.
func (r *Run) Change(line string) { r.Changes = append(r.Changes, line) }

// Set implements spec.RunRecord.
func (r *Run) Set(field string, v any) { r.Fields[field] = v }

// Finish implements spec.RunRecord.
func (r *Run) Finish(code int, outcome, summary string) error {
	r.Done, r.Code, r.Outcome, r.Summary = true, code, outcome, summary
	return nil
}
