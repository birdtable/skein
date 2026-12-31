package door

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A person's stop of a plan that still holds is done, and the engine ends
// only once the answer is taken; an agent's is refused, and one made of
// other fleets is not done and answers the fleets, and neither ends it.
//
// What it costs when this fails: an agent stops the Engine under every
// fleet on the machine, or the command that stopped it never hears so.
func TestTheStopCommand(t *testing.T) {
	t.Parallel()
	owned := []spec.EngineFleet{{Name: "acme"}}
	for name, tc := range map[string]struct {
		caller, plan, outcome string
		code                  int
		replan                []string
		ends                  bool
	}{
		"a person": {plan: spec.EngineMachinePlan(owned), outcome: spec.EngineActionDone, ends: true},
		"an agent": {caller: "hub", plan: spec.EngineMachinePlan(owned), outcome: spec.EngineActionRefused,
			code: ending.Code(ending.Refused)},
		"other fleets": {plan: spec.EngineMachinePlan(nil), outcome: spec.EngineActionRefused,
			code: ending.Code(ending.NotReady), replan: []string{"acme"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ended := make(chan struct{}, 1)
			c := newCommands(time.Now)
			c.stop, c.exitIn = func() { ended <- struct{}{} }, time.Hour
			k := &keeper{}
			if _, err := k.Own(spec.Fleet{Name: "acme", File: "/w/acme/skein.toml"}); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			commandRoutes(mux, k, c)
			s := httptest.NewServer(mux)
			t.Cleanup(s.Close)
			var q spec.EngineQueued
			m := spec.EngineCommand{Contract: spec.DoorVersion, Command: spec.EngineCommandStop, Plan: tc.plan, Caller: tc.caller}
			if code := served(t, s, http.MethodPost, ApplyPath, m, &q); code != http.StatusOK {
				t.Fatalf("the stop: %d", code)
			}
			if len(ended) != 0 {
				t.Fatal("the engine ended before the answer was taken")
			}
			var a spec.EngineApplied
			if code := served(t, s, http.MethodGet, AppliedPath+"/"+q.ID, nil, &a); code != http.StatusOK {
				t.Fatalf("the answer: %d", code)
			}
			if len(a.Actions) != 1 || a.Actions[0].Outcome != tc.outcome || a.Code != tc.code || !slices.Equal(a.Replan, tc.replan) {
				t.Errorf("answered %+v", a)
			}
			if tc.ends {
				<-ended
			} else if len(ended) != 0 {
				t.Error("the engine ended on a stop it did not do")
			}
		})
	}
}

// A stop whose answer nobody takes still ends the engine.
//
// What it costs when this fails: a command cut short after its stop leaves
// the Engine running, though it took the stop.
func TestAStopNobodyReadsStillEnds(t *testing.T) {
	t.Parallel()
	ended := make(chan struct{})
	c := newCommands(time.Now)
	c.stop, c.exitIn = func() { close(ended) }, time.Millisecond
	m := spec.EngineCommand{Command: spec.EngineCommandStop, Plan: spec.EngineMachinePlan(nil)}
	if _, err := c.takeMachine(m, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the engine did not end")
	}
}

func (k *keeper) Sizes() (spec.DatabaseSizeReader, error) { return &k.rows, nil }

func (k *keeper) DatabaseSchemas(context.Context) ([]spec.HeldSchema, error) { return nil, k.fail }

// sizeless is a keeper whose engine opened no machine's database.
type sizeless struct{ keeper }

func (*sizeless) Sizes() (spec.DatabaseSizeReader, error) {
	return nil, errors.New("this engine has no machine's database open")
}

// The databases' sizes are read through the door from the machine's
// database with no fleet owned, on their machine alone, an empty read is
// an empty list, and an engine with no machine's database is 500.
//
// What it costs when this fails: doctor and the report say no database
// grows, or read another machine's sizes as this one's.
func TestTheSizesReachTheMachinesDatabase(t *testing.T) {
	t.Parallel()
	c := spec.DoorVersion
	k := &keeper{}
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	for _, s := range []spec.DatabaseSize{
		{Machine: "box", Database: "fleet-acme", Day: day, MeasuredAt: day, Bytes: 4096},
		{Machine: "box", Database: "machine", Day: day, MeasuredAt: day, Unread: "permission denied"},
		{Machine: "other", Database: "machine", Day: day, MeasuredAt: day, Bytes: 1},
	} {
		if err := k.rows.PutDatabaseSize(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(h http.Handler, machine string) (int, spec.EngineSizes) {
		t.Helper()
		body := fmt.Sprintf(`{"contract":%d,"machine":%q,"since":%q}`, c, machine, day.Format("2006-01-02T15:04:05Z"))
		code, out := call(t, h, http.MethodPost, spec.EngineDatabaseSizesPath, body)
		var m spec.EngineSizes
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &m); err != nil || m.Contract != c || m.Sizes == nil {
				t.Fatalf("%s: %s (%v)", machine, out, err)
			}
		}
		return code, m
	}
	code, m := ask(Handler(k), "box")
	var got []string
	for _, s := range m.Sizes {
		got = append(got, fmt.Sprintf("%s %d %s", s.Database, s.Bytes, s.Unread))
	}
	if want := "fleet-acme 4096 ,machine 0 permission denied"; code != http.StatusOK || strings.Join(got, ",") != want {
		t.Errorf("box: %d %q, want %q", code, got, want)
	}
	if code, m := ask(Handler(k), "away"); code != http.StatusOK || len(m.Sizes) != 0 {
		t.Errorf("a machine with no rows: %d %+v, want 200 and none", code, m)
	}
	if code, _ := ask(Handler(&sizeless{}), "box"); code != http.StatusInternalServerError {
		t.Errorf("no machine's database: %d, want 500", code)
	}
}

// The databases' layouts are read through the door, none being an empty
// list, and a read that fails is refused.
//
// What it costs when this fails: doctor reads a failed read as an Engine
// that knows no database.
func TestTheSchemasAreReadThroughTheDoor(t *testing.T) {
	t.Parallel()
	want := fmt.Sprintf(`{"contract":%d,"schemas":[]}`, spec.DoorVersion)
	if code, out := call(t, Handler(&keeper{}), http.MethodGet, spec.EngineDatabaseSchemasPath, ""); code != http.StatusOK || strings.TrimSpace(out) != want {
		t.Errorf("none: %d %s, want 200 %s", code, out, want)
	}
	if code, out := call(t, Handler(&keeper{fail: errors.New("the disk is away")}), http.MethodGet, spec.EngineDatabaseSchemasPath, ""); code != http.StatusInternalServerError || !strings.Contains(out, "the disk is away") {
		t.Errorf("a failed read: %d %s, want 500 saying why", code, out)
	}
}
