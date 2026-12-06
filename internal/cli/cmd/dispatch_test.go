package cmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/plan"
)

// A note sent to a worker whose lead is not running starts the worker at
// once, with the note as its first prompt, and starts no one else (#128); the
// lead is sent nothing, since the run log's start line says it (#3602).
//
// What it costs when this fails: a note to an engineer waits until its lead
// is up and oriented, which on the night run was 160 holds against 10 for
// the cap.
func TestANoteToAWorkerStartsItWhileItsLeadStaysDown(t *testing.T) {
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 4

[agents]
hub = { kind = "lead", start = "on-demand", repo = "me/acme" }
builder = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
`)
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	dryRun(t, false)
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
	if code != 0 || len(p.starts()) != 1 || p.starts()[0] != "builder" {
		t.Fatalf("send: exit %d starts %v\n%s", code, p.starts(), out)
	}
	if strings.Contains(out, "waits for its parent") {
		t.Errorf("the worker waited for its lead:\n%s", out)
	}
	if n, err := inbox.Pending(envDirs(t), "acme", "hub"); err != nil || n != 0 {
		t.Errorf("the lead has %d notes that wake it, %v", n, err)
	}
	// The start's own line in the run log says it; the lead is sent nothing
	// that asks for nothing (#3602).
	if notes, _, err := inbox.Held(envDirs(t), "acme", "hub"); err != nil || len(notes) != 0 {
		t.Errorf("the lead was sent %+v %v", notes, err)
	}
}

const dispatchRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 4

[agents]
hub = { kind = "lead", repo = "me/acme" }
builder = { kind = "builder", reports_to = "hub", repo = "me/acme" }
`

// An agent a park holds down, whose lead is not at its prompt, starts at
// once for a note held in its inbox, as an on-demand one does (#128).
//
// What it costs when this fails: a parked builder, which is most of a
// fleet once agents are parked, waits for its lead with a note in its inbox.
func TestANoteHeldForAParkedWorkerStartsItWhileItsLeadIsDown(t *testing.T) {
	p := newProject(t, dispatchRoster)
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	path, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.HoldParked(path, "builder", "operator", "", fleetNow()); err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	if err := inbox.Post(envDirs(t), "acme", "builder", inbox.Note{ID: "send-1", At: fleetNow(), From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	started := slices.Contains(p.starts(), "builder")
	if !started || strings.Contains(out, "waits for its parent") {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
}

// start NAME by a person or a lead is the go for that agent: it starts
// while its lead is down, because the parent gate is a roster's first boot.
//
// What it costs when this fails: skein start builder answers "waits for its
// parent" and the person has to start the lead first.
func TestStartByNameDoesNotWaitForTheLead(t *testing.T) {
	p := newProject(t, dispatchRoster)
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	dryRun(t, false)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 0 || len(p.starts()) != 1 || p.starts()[0] != "builder" || strings.Contains(out, "waits for its parent") {
		t.Fatalf("start: exit %d starts %v\n%s", code, p.starts(), out)
	}
	if n, err := inbox.Pending(envDirs(t), "acme", "hub"); err != nil || n != 0 {
		t.Errorf("the lead has %d notes that wake it, %v", n, err)
	}
}
