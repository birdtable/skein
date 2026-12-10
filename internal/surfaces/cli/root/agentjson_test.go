package root

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// An agent's verb's --apply --json answer is one object: the fleet, each
// agent's line with its result and its reason and retry, null where it has
// none, the run's own reason and retry, and its ending, word and code.
//
// What it costs when this fails: a script reads another shape than the
// design's, or a null it branches on arrives as "" or goes missing.
func TestAnAgentsVerbAnswersOneObject(t *testing.T) {
	t.Parallel()
	d := agentsOf("acme", []ui.Outcome{
		{Name: "hub", Result: ui.ResultStarted},
		{Name: "builder-2", Result: ui.ResultNotStarted, Reason: reasons.CauseStartFailed},
	}, reasons.CauseStartFailed, 1)
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"fleet":"acme","agents":[` +
		`{"name":"hub","result":"started","reason":null,"retry":null},` +
		`{"name":"builder-2","result":"not_started","reason":"start_failed","retry":"safe"}],` +
		`"reason":"start_failed","retry":"safe","ending":{"word":"failed","code":1}}`
	if string(b) != want {
		t.Errorf("the answer is\n%s\nwant\n%s", b, want)
	}
	empty, err := json.Marshal(agentsOf("", nil, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(empty), `"agents":[]`) || !strings.Contains(string(empty), `"reason":null`) {
		t.Errorf("a run that told no agent answers %s, want agents [] and a null reason", empty)
	}
}

// A run of one agent that told no line of its own answers one, by its verb
// and whether it exited 0, every result one of the closed set.
//
// What it costs when this fails: stop NAME --json says "started", or a
// result arrives that no script was written for.
func TestOneAgentsRunSaysItsResult(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		verb string
		code int
		run  reasons.Token
		want string
	}{
		{names.Start, 0, "", ui.ResultStarted},
		{names.Start, 0, reasons.CauseQueued, ui.ResultQueued},
		{names.Start, 1, reasons.CauseStartFailed, ui.ResultNotStarted},
		{names.Stop, 0, "", ui.ResultStopped},
		{names.Stop, 5, reasons.CauseUnsavedWork, ui.ResultNotStopped},
		{names.Park, 0, "", ui.ResultParked},
		{names.Park, 5, reasons.CauseRefused, ui.ResultRefused},
		{names.Send, 0, "", ui.ResultSent},
		{names.Send, 5, reasons.CauseRefused, ui.ResultHeld},
		{names.Release, 0, "", ui.ResultSent},
		{names.Release, 4, reasons.CauseNotReady, ui.ResultRefused},
	} {
		got := resultFor(c.verb, c.code, c.run)
		if got != c.want || !slices.Contains(ui.Results(), got) {
			t.Errorf("%s exiting %d (%s) says %q, want %q", c.verb, c.code, c.run, got, c.want)
		}
	}
}

// Every agent's verb takes --json, and with --apply its answer is the one
// object on stdout, the person's lines on stderr, and the exit the text
// form's: a park with no roster to read names the agent, refused, not
// ready.
//
// What it costs when this fails: a script parses a page of a person's
// lines, or the exit code says one thing and the object another.
func TestAnAgentsVerbAnswersOnStdoutAlone(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	out, errOut, code := runStreams(t, []string{"park", "hub", "--apply", "--json", "--file", "no-such-roster.toml"})
	var d agentDoc
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("stdout is no one object: %v\n%s\nstderr:\n%s", err, out, errOut)
	}
	if code == 0 || d.Ending.Code != code || len(d.Agents) != 1 || d.Agents[0].Name != "hub" || d.Agents[0].Result != ui.ResultRefused ||
		d.Reason == nil || d.Agents[0].Reason == nil || *d.Agents[0].Reason != *d.Reason {
		t.Errorf("exit %d answered %+v\nstdout:\n%s\nstderr:\n%s", code, d, out, errOut)
	}
	if !strings.Contains(errOut, "reason: ") {
		t.Errorf("the person's lines and the reason line are not on stderr:\n%s", errOut)
	}
}
