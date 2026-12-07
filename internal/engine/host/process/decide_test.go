package process

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// decided is a fleet's database that keeps the decisions put into it, or
// refuses them with err.
type decided struct {
	fleetDB
	rows   []spec.Decision
	events []string
	err    error
}

func (d *decided) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	d.events = append(d.events, e.ID)
	return nil
}

func (d *decided) PutDecision(_ context.Context, row spec.Decision) error {
	if d.err != nil {
		return d.err
	}
	d.rows = append(d.rows, row)
	return nil
}

// A guard's question of an owned fleet is answered over the socket's own
// handler, its row written before the answer leaves. Where the row can't be
// written no answer is given, and an event that is no guard's question, or of
// a fleet not owned, is left to the hook; none of those writes a row.
//
// What it costs when this fails: a call is let through with nothing to show
// who let it, or the engine answers for a fleet it does not keep.
func TestAGuardsQuestionIsAnsweredOnceItsRowIsWritten(t *testing.T) {
	t.Parallel()
	asked := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	now := asked.Add(time.Second)
	db := &decided{o: &opened{}, name: "acme"}
	fl := NewFleets(func() time.Time { return now })
	fl.open = func(string) (FleetDatabase, error) { return db, nil }
	var answers spec.HookDecision
	fl.host = "box"
	fl.decide = func(ctx context.Context, ask spec.HookAsk, fleet spec.Fleet, put PutEvent) (spec.HookAnswer, error) {
		if fleet.Name != "acme" || fleet.Env["HOME"] != "/home/acme" {
			t.Errorf("decided for %+v, want acme with the environment it was listed with", fleet)
		}
		if err := put(ctx, spec.SpoolEvent{ID: ask.ID + ".stop.1"}, nil); err != nil {
			return spec.HookAnswer{}, err
		}
		return spec.HookAnswer{Contract: spec.ContractVersion, Decision: answers, Exit: 2}, nil
	}
	file := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fl.own(spec.Fleet{Name: "acme", File: file, Env: map[string]string{"HOME": "/home/acme"}}, true); err != nil {
		t.Fatal(err)
	}
	h := door.Handler(fl)
	ask := func(change func(*spec.HookAsk)) (int, spec.HookAnswer) {
		t.Helper()
		q := spec.HookAsk{Contract: spec.ContractVersion, ID: "q1", Runtime: "claude", Event: "PreToolUse", Guard: "gate",
			Caller: spec.HookCaller{Project: "acme", Agent: "hub", Run: "r1"}, Payload: []byte(strings.Repeat("x", 100<<10)), Started: asked}
		change(&q)
		b, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, spec.HookAskPath, strings.NewReader(string(b))))
		var a spec.HookAnswer
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, a
	}

	for i, c := range []struct {
		said    spec.HookDecision
		outcome string
	}{{spec.HookAllow, spec.DecisionAllow}, {spec.HookRefuse, spec.DecisionDeny}, {spec.HookPrompt, spec.DecisionUnread}} {
		answers = c.said
		code, a := ask(func(*spec.HookAsk) {})
		want := spec.Decision{ID: "q1", Project: "acme", Machine: "box", Agent: "hub", Run: "r1", Rule: "gate", Hook: "PreToolUse",
			Outcome: c.outcome, Asked: asked, Decided: now}
		if code != http.StatusOK || a.Decision != c.said || a.Exit != 2 {
			t.Fatalf("%s: %d %+v", c.said, code, a)
		}
		if len(db.rows) != i+1 || !db.rows[i].Asked.Equal(want.Asked) {
			t.Fatalf("%s: rows %+v", c.said, db.rows)
		}
		got := db.rows[i]
		got.Asked = want.Asked
		if got != want {
			t.Errorf("%s: the row is %+v, want %+v", c.said, got, want)
		}
	}

	if want := []string{"q1.stop.1", "q1.stop.1", "q1.stop.1"}; !slices.Equal(db.events, want) {
		t.Errorf("the fleet's database holds the events %q, want %q", db.events, want)
	}
	kept := len(db.rows)
	for _, c := range []struct {
		what   string
		change func(*spec.HookAsk)
		status int
	}{
		{"an event with no guard", func(q *spec.HookAsk) { q.Guard = "" }, http.StatusNotFound},
		{"a fleet not owned", func(q *spec.HookAsk) { q.Caller.Project = "tidy" }, http.StatusNotFound},
		{"a question with no id", func(q *spec.HookAsk) { q.ID = "" }, http.StatusBadRequest},
		{"another contract", func(q *spec.HookAsk) { q.Contract++ }, http.StatusConflict},
	} {
		if code, _ := ask(c.change); code != c.status {
			t.Errorf("%s: %d, want %d", c.what, code, c.status)
		}
	}
	db.err = errors.New("the disk is full")
	if code, _ := ask(func(*spec.HookAsk) {}); code != http.StatusInternalServerError {
		t.Errorf("a row that can't be written: %d, want no answer", code)
	}
	if len(db.rows) != kept {
		t.Errorf("rows written by the questions left unanswered: %+v", db.rows[kept:])
	}
}
