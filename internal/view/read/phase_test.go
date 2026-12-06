package read_test

import (
	"context"
	"errors"
	"testing"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/phase"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// The home's row for each project says how many of its agents are working,
// counted from the states the snapshot derives, and its phase as the brief
// reads it: acme's phase file, and building for tidy, whose skein.toml has
// no [phase].
//
// What it costs when this fails: a project whose agents are all working
// shows a dash for Working and for Phase.
func TestTheHomeCountsWorkingAgentsAndReadsThePhase(t *testing.T) {
	r := read.New(readtest.Config(t))
	h, err := r.Home(bg)
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Snapshot(bg, "acme", readtest.Now)
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, a := range s.Agents[:4] {
		if a.State == string(contract.Working) {
			want++
		}
	}
	if want == 0 {
		t.Fatal("the fixture has no working agent: the count proves nothing")
	}
	byName := map[string]api.ProjectSummary{}
	for _, p := range h.Projects {
		byName[p.Name] = p
	}
	acme, tidy := byName["acme"], byName["tidy"]
	if acme.Working == nil || *acme.Working != want {
		t.Errorf("acme's working %v, want %d", acme.Working, want)
	}
	if tidy.Working == nil || *tidy.Working != 0 {
		t.Errorf("tidy's working %v, want 0", tidy.Working)
	}
	if p := acme.Phase; p == nil || p.Name != "building" || p.Source != api.FromGit || p.Since == nil || p.Since.Format("2006-01-02") != "2026-10-19" {
		t.Errorf("acme's phase %+v", p)
	}
	if p := tidy.Phase; p == nil || p.Name != "building" || p.Source != api.FromRoster || p.Since != nil {
		t.Errorf("tidy's phase %+v", p)
	}
	if s.Phase == nil || s.Phase.Name != "building" {
		t.Errorf("the snapshot's phase %+v", s.Phase)
	}
}

// A phase file that does not read is null on the home and the snapshot,
// with the reader's own reason, and a stale read says it is stale.
//
// What it costs when this fails: the page shows a dash with no reason, or
// an old phase as today's.
func TestAPhaseThatDoesNotReadSaysWhy(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Phase = func(context.Context, *formation.Formation) phase.Reading {
		return phase.Reading{Configured: true, Err: errors.New("phase.json in acme/hq: the phase file has no decision")}
	}
	h, err := read.New(cfg).Home(bg)
	if err != nil {
		t.Fatal(err)
	}
	if h.Projects[0].Phase != nil {
		t.Errorf("an unread phase is %+v", h.Projects[0].Phase)
	}
	found := false
	for _, u := range h.Unread {
		found = found || u.What == "acme's phase" && u.Why == "phase.json in acme/hq: the phase file has no decision"
	}
	if !found {
		t.Errorf("the home does not say why acme's phase is unread: %+v", h.Unread)
	}

	cfg.Phase = func(context.Context, *formation.Formation) phase.Reading {
		return phase.Reading{Configured: true, Stale: true, File: phase.File{Phase: "paused", Since: "a while ago", Decision: "ruling 9"}}
	}
	s, err := read.New(cfg).Snapshot(bg, "acme", readtest.Now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Phase == nil || s.Phase.Name != "paused" || s.Phase.Since != nil {
		t.Errorf("a stale phase %+v", s.Phase)
	}
	stale := false
	for _, u := range s.Unread {
		stale = stale || u.What == "the phase"
	}
	if !stale {
		t.Errorf("a stale phase is not said: %+v", s.Unread)
	}
}
