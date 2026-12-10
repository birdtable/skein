package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// lateRows is the Engine's rows of one fleet, read by kind, or unread.
type lateRows struct {
	events []spec.SpoolEvent
	unread string
}

func (r lateRows) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return r.OfKind(project, "", from, to)
}

func (r lateRows) OfKind(_, kind string, _, _ time.Time) (spec.SpoolRead, error) {
	if r.unread != "" {
		return spec.SpoolRead{Unread: []string{r.unread}}, nil
	}
	var out spec.SpoolRead
	for _, e := range r.events {
		if kind == "" || e.Kind == kind {
			out.Events = append(out.Events, e)
		}
	}
	return out, nil
}

// doctor reads the last hour's tool calls the Engine did not answer in time
// from its rows, and says what could not be read when they can't be, never
// a count of none.
//
// What it costs when this fails: a fleet whose Engine answers late all day
// shows a doctor with nothing to say.
func TestDoctorSaysHowManyToolCallsTheEngineAnsweredLate(t *testing.T) { //nolint:paralleltest // serial: it wires the build's event source
	rows := lateRows{events: []spec.SpoolEvent{
		{Kind: spec.SpoolToolBefore, Data: map[string]any{spec.KeyAnsweredAlone: int64(900), spec.KeyReasonCode: "door_mismatch"}},
		{Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": spec.GuardEngine, "decision": "deny", spec.KeyReasonCode: "engine_slow"}},
	}}
	restore := spec.RegisterEvents(func(string) spec.EventSource { return rows })
	t.Cleanup(restore)
	got := strings.Join(lateAnswers(paths.Dirs{State: "/state"}, "acme", time.Now()), "\n")
	if !strings.Contains(got, "1 tool call went ahead without its answer") || !strings.Contains(got, "(door_mismatch 1)") || !strings.Contains(got, "1 tool call was refused for want of it (engine_slow 1)") {
		t.Errorf("doctor says %q", got)
	}
	rows = lateRows{unread: "skein-engine's event rows: no answer within 5s"}
	if got := strings.Join(lateAnswers(paths.Dirs{State: "/state"}, "acme", time.Now()), "\n"); !strings.Contains(got, "is unread: skein-engine's event rows: no answer within 5s") {
		t.Errorf("with the rows unread doctor says %q", got)
	}
}
