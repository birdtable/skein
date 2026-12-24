package root

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
)

// A verb of one agent with its name left out or empty is a usage error, on
// the reason no_name, for a person and an agent alike, whatever else its line
// says: it never reads as the whole fleet, which start and stop name.
//
// What it costs when this fails: a script whose $NAME is empty stands every
// agent down, or an agent that forgot the name gets a plan for the fleet.
func TestAVerbOfOneAgentNeedsItsName(t *testing.T) {
	const reason = "reason: no_name · retry: no"
	verbs := namesAgent()
	if len(verbs) != 10 {
		t.Errorf("%d verbs need an agent's name, want 10", len(verbs))
	}
	refused := func(argv []string, why string) {
		t.Helper()
		argv = append(argv, "--file", "no-such-roster.toml")
		for _, agent := range []string{"", "builder"} {
			t.Setenv("SKEIN_AGENT", agent)
			_, errOut, code := runStreams(t, argv)
			if code != 2 || !strings.Contains(errOut, why+"\n") || !strings.HasSuffix(errOut, reason+"\n") {
				t.Errorf("SKEIN_AGENT=%q skein %q: exit %d, want 2, %q and %q\n%s", agent, argv, code, why, reason, errOut)
			}
		}
	}
	for path, whole := range verbs {
		c, _, err := newRoot("", "").Find(names.Argv(path))
		if err != nil || pathOf(c) != path {
			t.Errorf("the tree has no %s: %v", path, err)
			continue
		}
		none := "skein " + path + ": name an agent"
		if whole != "" {
			none += ". The whole fleet is: skein " + whole
		}
		refused(names.Argv(path), none)
		for _, empty := range []string{"", " "} {
			refused(names.Argv(path, empty), "skein "+path+": the agent's name is empty. Name one.")
		}
	}
	refused(names.Argv(names.Stop, "builder", ""), "the agent's name is empty. Name one.")
	refused(names.Argv(names.Stop, "--team", ""), "the team's name is empty. Name one.")
	refused(names.Argv(names.Rename, "builder", ""), "the new name is empty. Name one.")
	refused(names.Argv(names.Send, "--held"), "skein agent send: name an agent")

	t.Setenv("SKEIN_AGENT", "")
	out, _, code := runStreams(t, names.Argv(names.Stop, "--json"))
	var doc agentDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 2 || doc.Reason == nil || *doc.Reason != "no_name" || len(doc.Agents) != 0 {
		t.Errorf("agent stop --json with no name: exit %d, %v\n%s", code, err, out)
	}
	// a team is a name of its own, and a name that is there is not refused here
	for _, argv := range [][]string{names.Argv(names.Stop, "--team", "core"), names.Argv(names.Start, "builder")} {
		if _, errOut, _ := runStreams(t, append(argv, "--file", "no-such-roster.toml")); strings.Contains(errOut, "no_name") {
			t.Errorf("skein %v is refused for want of a name:\n%s", argv, errOut)
		}
	}
}

// A person's --apply does nothing but say so, once and on stderr, and the
// command runs as it would without; an agent's is the word it acts on, and
// nothing is said of it.
//
// What it costs when this fails: a person's old script breaks a release before
// it was told to change, or a --json answer has a line in it that is no JSON.
func TestAPersonsApplyIsSaidToDoNothing(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT and swaps the process's streams
	const line = "--apply isn't needed: skein acts without it. From v0.7 it's refused.\n"
	for _, argv := range [][]string{names.Argv(names.Start, "builder"), names.Argv(names.Remove, "builder", "--yes"), names.Argv(names.Stop, "builder", "--json"), names.Argv(names.Up, "--quiet")} {
		argv = append(argv, "--file", "no-such-roster.toml")
		for agent, want := range map[string]int{"": 1, "builder": 0} {
			t.Setenv("SKEIN_AGENT", agent)
			out, errOut, code := runStreams(t, append(slices.Clone(argv), "--apply"))
			if n := strings.Count(errOut, line); n != want || strings.Contains(out, line) {
				t.Errorf("SKEIN_AGENT=%q skein %v --apply says it %d times on stderr, want %d\n%s%s", agent, argv, n, want, out, errOut)
			}
			if agent != "" {
				continue
			}
			if _, bare, was := runStreams(t, argv); was != code || strings.Contains(bare, line) {
				t.Errorf("skein %v exits %d, and %d with --apply\n%s", argv, was, code, bare)
			}
		}
	}
}

// A list never asks: with several fleets registered and none named, each
// noun's list answers or says how to name one, of a person at a terminal too.
//
// What it costs when this fails: a script or an agent that lists waits for a
// key nobody presses.
func TestAListNeverAsks(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT and the folder
	for _, noun := range []string{names.Fleet, names.Team, names.Agent, names.Kind} {
		for _, argv := range [][]string{{noun}, {noun, names.List}} {
			if qs := pickerAsks(t, "", argv...); len(qs) != 0 {
				t.Errorf("skein %v asked %v", argv, qs)
			}
		}
	}
}
