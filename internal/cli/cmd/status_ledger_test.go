package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
)

// A live trial: up at its cap started one agent and queued
// the other, and status showed the queued one as its last run ended,
// stopped unexpectedly or not started, while plan said "queued 1st: cap 1
// reached". status says what the plan said: queued, with the plan's reason,
// while the hold stands, and the agent just started reads starting, from
// its live pane, until its record lands. Once a live session record speaks
// for the queued agent, it keeps the record's state.
//
// What it costs when this fails: a person reads a queued agent as crashed,
// and starts by hand what the queue was about to start.
func TestQueuedOrStartingIsStatusOwn(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment (t.Setenv) and swaps the package's waits, and dryRun swaps con.DryRun()
	p := newProject(t, fmt.Sprintf(twoTops, 1))
	p.worktree(t, "hub")
	p.worktree(t, "solo")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); len(p.starts()) != 1 || !strings.Contains(out, "cap 1 reached") {
		t.Fatalf("up at cap 1: exit %d, starts %v\n%s", code, p.starts(), out)
	}
	paneRounds(t, envDirs(t), p.file)()
	read := func() map[string]AgentStatus {
		t.Helper()
		rep, code := ReadStatus(context.Background(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("status: exit %d", code)
		}
		out := map[string]AgentStatus{}
		for _, a := range rep.Agents {
			out[a.Name] = a
		}
		return out
	}
	started, queued := "hub", "solo"
	if !strings.Contains(p.starts()[0], "hub") {
		started, queued = queued, started
	}
	got := read()
	if q := got[queued]; q.State != string(contract.Queued) || q.Why != "queued: skein.toml's cap 1 reached (1 running)" {
		t.Errorf("the queued %s: %s %q, want queued with the plan's reason", queued, q.State, q.Why)
	}
	if s := got[started]; s.State != string(contract.Starting) {
		t.Errorf("the %s just started: %s %q, want starting", started, s.State, s.Note)
	}

	// Its pane runs, so a hold skein-engine has on its next start says nothing yet.
	q := &heldfake.Queue{}
	if err := q.HoldStart(t.Context(), spec.HostQueued{Project: "acme", Machine: agentrows.Machine(), Agent: started, Reason: "too little memory"}); err != nil {
		t.Fatal(err)
	}
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	swap(t, &EngineHostQueue, func(string) spec.EngineHostQueue { return q })
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	if s := read()[started]; s.State != string(contract.Starting) {
		t.Errorf("the %s whose pane runs, held by the Engine: %s %q, want starting", started, s.State, s.Why)
	}

	// A live record speaks for the queued agent: the record's state, not the ledger's hold.
	p.session(t, map[string]string{queued: "busy"})
	if q := read()[queued]; q.State == string(contract.Queued) {
		t.Errorf("the %s a live record speaks for still reads queued: %q", queued, q.Why)
	}
}
