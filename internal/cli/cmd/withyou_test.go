package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/plan"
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

// A park or a stop the Engine applies for an agent, of one the operator has
// focused on, is refused by that agent's name, as in its own shell: the
// Command's context says who asks. A person's goes through, and work that
// names no caller in a process of several fleets does not.
//
// What it costs when this fails: a lead's park, handed to the Engine as the
// operator starts to type, closes the session they are typing in.
func TestAFocusHoldsAgainstTheCommandsOwnCaller(t *testing.T) {
	dryRun(t, false)
	t.Setenv("SKEIN_AGENT", "")
	t.Cleanup(environ.MustBeCarried())
	fl := &crew{}
	fl.Agents = []plan.Agent{{Name: "builder", WithYou: "with you since 10:52Z"}}
	fl.Dirs, fl.Roster = envDirs(t), &formation.Formation{Project: "acme"}
	by := func(agent string) context.Context {
		return context.WithValue(t.Context(), actingKey{}, &acting{agent: agent, project: "acme"})
	}
	for _, c := range []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"an agent's", by("hub"), "a park of it by hub waits until the focus ends"},
		{"its own", by("builder"), ""},
		{"a person's", by(""), ""},
		{"nobody's", t.Context(), errNoCaller.Error()},
	} {
		out, code := capture(t, func() int { return fl.talkRefuses(c.ctx, ledger.WithYouPark, "builder") })
		if (code != 0) != (c.want != "") || !strings.Contains(out, c.want) {
			t.Errorf("%s park: exit %d, want %q\n%s", c.name, code, c.want, out)
		}
	}
	ls, _, err := ledger.Read(fl.Dirs, "acme")
	if err != nil || len(ls) != 1 || ls[0].By != "hub" {
		t.Errorf("the ledger's lines: %+v %v, want the one refusal, hub's", ls, err)
	}
}
