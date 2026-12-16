package watch

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent's rows pared to DataKeys give the findings and the due time the
// whole rows give, in the states the watch tells.
//
// What it costs when this fails: the worker keeps less of a day of events
// to save its memory, and a finding that read a key it dropped is never
// told, or told wrong.
func TestParedRowsGiveTheFindingsOfWholeRows(t *testing.T) {
	t.Parallel()
	limit := ev(1, spec.SpoolTurnError, map[string]any{"error": contract.TurnLimit, "why": contract.TurnLimit})
	scenes := map[contract.State][]spec.SpoolEvent{
		contract.Idle: {
			ev(0, spec.SpoolToolBefore, map[string]any{"tool": "Bash"}),
			ev(1, spec.SpoolTurnEnd, nil),
			ev(2, spec.SpoolTurnStart, map[string]any{"from": "shop-lead"}),
			ev(3, spec.SpoolAttention, map[string]any{"why": "idle", "type": "idle_prompt"}),
		},
		contract.Working: {
			ev(0, spec.SpoolToolBefore, map[string]any{"tool": "Bash", "target": "go test"}),
			ev(1, spec.SpoolTurnEnd, map[string]any{"background_tasks": float64(2)}),
		},
		contract.WaitingOnYou: {
			ev(0, spec.SpoolAttention, map[string]any{"why": "permission", "tool": "Bash", "call": "git push", "type": "permission_prompt"}),
			ev(1, spec.SpoolAttention, map[string]any{"why": "question", spec.KeyQuestion: "which branch?"}),
		},
		contract.StoppedUnexpectedly: {limit, ev(2, spec.SpoolNotified, map[string]any{"finding": TurnLimited, "since": limit.TS, "until": limit.TS.Add(time.Hour)})},
	}
	for state, events := range scenes {
		for i := range events {
			if events[i].Data == nil {
				events[i].Data = map[string]any{}
			}
			events[i].Data["payload"] = strings.Repeat("x", 1<<10)
			events[i].Data["cwd_listing"] = []any{"a", "b"}
		}
		pared := make([]spec.SpoolEvent, len(events))
		for i, e := range events {
			pared[i] = Pare(e)
			if _, ok := pared[i].Data["payload"]; ok {
				t.Fatalf("%s: row %d keeps its payload", state, i)
			}
		}
		a := builder
		a.State = state
		for _, minute := range []int{5, 16, 20, 90, 600} {
			now := t0.Add(time.Duration(minute) * time.Minute)
			if got, want := Assess(a, pared, now, Defaults), Assess(a, events, now, Defaults); !reflect.DeepEqual(got, want) {
				t.Errorf("%s at +%dm: pared rows give %+v, whole rows %+v", state, minute, got, want)
			}
			gotAt, gotWhy := Due(a, pared, now, Defaults)
			wantAt, wantWhy := Due(a, events, now, Defaults)
			if !gotAt.Equal(wantAt) || gotWhy != wantWhy {
				t.Errorf("%s at +%dm: pared rows are due %v %q, whole rows %v %q", state, minute, gotAt, gotWhy, wantAt, wantWhy)
			}
		}
	}
}

// Pare leaves the row it is given as it was: the reader's own copy of the
// data is not cut.
func TestPareKeepsTheRowsOwnData(t *testing.T) {
	t.Parallel()
	e := ev(0, spec.SpoolAttention, map[string]any{"why": "idle", "payload": "x"})
	_ = Pare(e)
	if _, ok := e.Data["payload"]; !ok {
		t.Error("Pare cut the data of the row it was given")
	}
}

// Every key of an event's data the package's own code reads is in DataKeys.
//
// What it costs when this fails: a new finding reads a key the worker's
// kept rows no longer hold, and never fires on the Engine's own reading.
func TestDataKeysNameEveryKeyThePackageReads(t *testing.T) {
	t.Parallel()
	read := regexp.MustCompile(`(?:\.Str\("|\.Data\[")([a-z_]+)"`)
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := f.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range read.FindAllStringSubmatch(string(src), -1) {
			if !slices.Contains(DataKeys, m[1]) {
				t.Errorf("%s reads data key %q, which DataKeys does not name", name, m[1])
			}
		}
	}
	if !slices.Contains(DataKeys, spec.KeyQuestion) {
		t.Error("DataKeys lacks spec.KeyQuestion, which question.go reads")
	}
}
