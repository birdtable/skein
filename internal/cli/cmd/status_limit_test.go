package cmd

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A turn the account's usage limit ended reads in skein status as idle with
// "limit, until <reset>", the reset of its account's full window as the
// switcher read it, and the reset is carried to the stall and wait round;
// with no full window read, the same turn says "limit, reset unread", never
// plain idle (R5).
//
// What it costs when this fails: a limited agent reads idle, so a lead wakes
// it into the same wall, or nobody knows when the fleet comes back.
func TestStatusSaysALimitedAgentsReset(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads and the switcher's folder
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.session(t, map[string]string{"builder": "idle"})
	now := time.Now()
	week := now.Add(2*time.Hour + 40*time.Minute).UTC().Truncate(time.Minute)
	hooks := []spec.LastHook{{Session: "11111111-1111-4111-8111-111111111110", Agent: "builder", Kind: contract.HookTurnError, Why: contract.TurnLimit, At: now.Add(-10 * time.Minute)}}
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{hooks: hooks} })
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	builder := func(pct int) AgentStatus {
		t.Helper()
		sw := switcherAt(t, now, week, pct)
		swap(t, &account.Dir, func(environ.Env) (string, error) { return sw, nil })
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("status ended %d", code)
		}
		for _, a := range r.Agents {
			if a.Name == "builder" {
				return a
			}
		}
		t.Fatalf("no builder in %+v", r.Agents)
		return AgentStatus{}
	}
	want := "limit, until " + week.Format("15:04Z")
	if a := builder(100); a.State != string(contract.Idle) || !strings.HasPrefix(a.Note, want) || !a.limitUntil.Equal(week) {
		t.Errorf("a full week: %s %q, reset %v, want idle %q", a.State, a.Note, a.limitUntil, want)
	}
	if a := builder(40); a.State != string(contract.Idle) || !strings.HasPrefix(a.Note, contract.LimitNote) || !a.limitUntil.IsZero() {
		t.Errorf("no full window read: %s %q, reset %v, want idle %q", a.State, a.Note, a.limitUntil, contract.LimitNote)
	}
}
