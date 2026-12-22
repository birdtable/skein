package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Status says "with you since X until Y" for a running agent
// the operator typed /skein:focus in, and nothing for one whose focus ran
// out, one they released, or one that only had an ordinary prompt a minute
// ago (the controls).
//
// What it costs when this fails: a lead parks an agent the operator asked
// the fleet to leave alone because status never showed it, or sees "with
// you" on agents nobody is talking to.
func TestStatusSaysWhoIsWithYou(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	now := time.Date(2026, 10, 28, 11, 17, 0, 0, time.UTC)
	for _, c := range []struct {
		who  string
		ago  time.Duration
		head string
	}{
		{"designer", 25 * time.Minute, "/skein:focus"},
		{"hourly", 40 * time.Minute, "/skein:focus 1h"},
		{"lapsed", 40 * time.Minute, "/skein:focus"},
		{"released", 25 * time.Minute, "/skein:focus 1h"},
		{"released", 5 * time.Minute, "/skein:unfocus"},
		{"typed", time.Minute, "look again at the footer"},
		{"started", time.Minute, "Act on skein's brief: go on with B-12"},
	} {
		e := event.Event{TS: now.Add(-c.ago), Project: "acme", Agent: c.who, Kind: event.TurnStart, Src: "hook", Data: map[string]any{"head": c.head}}
		if err := book.Append(envDirs(t), e); err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"designer", "hourly", "lapsed", "released", "typed", "started"}
	r := StatusReport{dirs: envDirs(t)}
	for _, n := range names {
		r.Agents = append(r.Agents, AgentStatus{Name: n, State: "idle"})
	}
	markTalking(&formation.Formation{Project: "acme"}, &r, now)
	for i, want := range []string{"with you since 10:52Z until 11:22Z", "with you since 10:37Z until 11:37Z", "", "", "", ""} {
		got := r.Agents[i].Note
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", names[i], got, want)
		}
	}
}
