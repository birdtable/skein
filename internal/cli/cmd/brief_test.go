package cmd

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// registerAcme keeps the fixture roster as acme in the registry of a fresh
// state folder.
func registerAcme(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	file, err := filepath.Abs("../../app/rostertree/testdata/acme.toml")
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(envDirs(t).State)
	e := spec.ProjectEntry{Name: "acme", File: file, Registered: time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)}
	if err := projectfake.At(state).PutProject(t.Context(), e); err != nil {
		t.Fatal(err)
	}
}

// The brief tells an agent who it is and, where the roster says, what it is
// responsible for. SessionStart runs at every start
// and after every compaction, so the line comes back each time.
//
// What it costs when this fails: an agent spawned or compacted has no idea
// what it owns, or is told a summary that belongs to another agent.
func TestTheBriefSaysWhatTheAgentIsResponsibleFor(t *testing.T) {
	registerAcme(t)
	got := Brief(envDirs(t), "acme", "builder-2")
	says(t, "builder-2's brief", got,
		"you are          builder-2, builder on shop, reporting to shop-lead",
		"responsible for  The shop's tickets, one at a time, each gated before review.",
		"card             roles/builder.md")
	hub := Brief(envDirs(t), "acme", "hub")
	says(t, "hub's brief", hub, "reporting to the operator", "reporting to you shop-lead", "responsible for  Delivery")
	if lead := Brief(envDirs(t), "acme", "shop-lead"); strings.Contains(lead, "responsible for") || !strings.Contains(lead, "you are") {
		t.Errorf("shop-lead has no summary, and its brief said:\n%s", lead)
	}
	for _, c := range [][2]string{{"acme", "nobody"}, {"tidy", "hub"}} {
		if b := Brief(envDirs(t), c[0], c[1]); b != "" {
			t.Errorf("%s/%s is not in the registry's roster and was briefed:\n%s", c[0], c[1], b)
		}
	}
	if len(got) > maxBrief {
		t.Errorf("the brief is %d characters, over %d", len(got), maxBrief)
	}
}

// The hook writes the brief on SessionStart, for a session skein started,
// and, with no roster handed to it, says the roster is unread and still exits 0 (R5, R9).
//
// What it costs when this fails: a session skein started begins without the
// brief, or a hook with no registry to read fails the session's start.
func TestSessionStartPrintsTheBrief(t *testing.T) {
	registerAcme(t)
	roster, err := filepath.Abs("../../app/rostertree/testdata/acme.toml") // a launch hands the session its roster
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_ROSTER", roster)
	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_AGENT", "builder-2")
	t.Setenv("CLAUDE_PID", "")
	swap[io.Reader](t, &hookIn, strings.NewReader(`{"session_id":"s","source":"compact"}`))
	var b strings.Builder
	swap[io.Writer](t, &briefOut, &b)
	if code := Hook("claude", "SessionStart", ""); code != 0 {
		t.Fatalf("exit %d", code)
	}
	says(t, "the hook's stdout", b.String(), "responsible for  The shop's tickets")
	b.Reset()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("SKEIN_ROSTER", "")                 // a session that was not handed its roster
	hookIn = strings.NewReader(`{}`)
	if code := Hook("claude", "SessionStart", ""); code != 0 || !strings.Contains(b.String(), "SKEIN_ROSTER") || !strings.Contains(b.String(), strings.Trim(js(filepath.Join("builder-2", "wake")), `"`)) {
		t.Errorf("no roster: exit %d:\n%s", code, b.String())
	}
}
