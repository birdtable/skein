package root

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An agent's verb's --json answer is one object: the fleet, each
// agent's line with its result and its reason and retry, null where it has
// none, the run's own reason and retry, and its ending, word and code.
//
// What it costs when this fails: a script reads another shape than the
// design's, or a null it branches on arrives as "" or goes missing.
func TestAnAgentsVerbAnswersOneObject(t *testing.T) { //nolint:paralleltest // ui.Detailed is the run's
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
	was := ui.Detailed.Swap(&ui.Detail{Plan: map[string]int{"schema": 1}})
	planned, err := json.Marshal(agentsOf("acme", nil, "", 0))
	ui.Detailed.Store(was)
	if err != nil || !strings.HasSuffix(string(planned), `"ending":{"word":"done","code":0},"plan":{"schema":1}}`) {
		t.Errorf("a dry run's plan is not under its own key: %v %s", err, planned)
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
		{names.Send, 5, reasons.CauseRefused, ui.ResultRefused},
		{names.Send, 4, reasons.CauseNotReady, ui.ResultRefused},
	} {
		got := resultFor(asking{verb: c.verb}, c.code, c.run)
		if got != c.want || !slices.Contains(ui.Results(), got) {
			t.Errorf("%s exiting %d (%s) says %q, want %q", c.verb, c.code, c.run, got, c.want)
		}
		dry := c.want
		if c.code == 0 && c.run == "" {
			dry = ui.ResultPlanned
		}
		if got := resultFor(asking{verb: c.verb, dry: true}, c.code, c.run); got != dry {
			t.Errorf("a dry run of %s exiting %d (%s) says %q, want %q", c.verb, c.code, c.run, got, dry)
		}
	}
}

// The one agent a run is of is the one it named, and none for a run of a
// kind, of several agents, or of a send that only lists or takes back notes.
//
// What it costs when this fails: a script reads that a kind started, or that
// a note it took back was sent.
func TestARunNamesTheAgentItIsOf(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	for line, want := range map[string]string{
		"agent stop hub":                      "hub",
		"agent stop hub builder-2":            "",
		"agent pause hub":                     "hub",
		"agent send hub":                      "hub",
		"agent send hub hello":                "", // the send tells it, once it has read the roster
		"agent send hub builder-2":            "",
		"agent send hub --body-file brief.md": "hub",
		"agent send hub builder-2 noon":       "",
		"agent send hub builder-2 --held":     "",
		"agent send hub --held --dry-run":     "",
		"agent send hub --held":               "hub",
		"agent send hub --withdraw send-1a":   "",
		"agent run builder":                   "",
		"fleet stop":                          "",
	} {
		c, rest, err := newRoot("dev", "").Find(strings.Fields(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if err := c.ParseFlags(rest); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if got := namedBy(c, c.Flags().Args()); got != want {
			t.Errorf("%s is of %q, want %q", line, got, want)
		}
	}
}

// Where the run told its one agent fell short, the agent's reason is the
// run's own, the one its last line names; an agent that did what was asked
// keeps none, and a fleet's agents keep theirs.
//
// What it costs when this fails: the object and the reason line name two
// causes for one refusal.
func TestOneAgentsReasonIsTheRuns(t *testing.T) { //nolint:paralleltest // ui.Outcomes is the run's
	was := ui.Outcomes()
	t.Cleanup(func() { ui.SwapOutcomes(was) })
	park := asking{verb: names.Park}
	refused := ui.Outcome{Name: "hub", Result: ui.ResultRefused, Reason: reasons.CauseRefused}
	started := ui.Outcome{Name: "hub", Result: ui.ResultStarted}
	for _, c := range []struct {
		name string
		told []ui.Outcome
		want reasons.Token
	}{
		{"hub", []ui.Outcome{refused}, reasons.CauseNotIdle},
		{"hub", nil, reasons.CauseNotIdle},
		{"hub", []ui.Outcome{started}, ""},
		{"", []ui.Outcome{refused}, reasons.CauseRefused},
	} {
		ui.SwapOutcomes(c.told)
		got := outcomesOf(park, c.name, 5, reasons.CauseNotIdle)
		if len(got) != 1 || got[0].Name != "hub" || got[0].Reason != c.want {
			t.Errorf("a run of %q told %+v answers %+v, want the reason %q", c.name, c.told, got, c.want)
		}
	}
}

// An agent the verb fell short for has a reason though the run names none, as
// a run whose code is another program's does not, and though its code is no
// ending's.
//
// What it costs when this fails: a script reads a refused agent with a null
// reason and retry, and cannot tell whether to try again.
func TestAnAgentThatFellShortAlwaysHasAReason(t *testing.T) { //nolint:paralleltest // ui.Outcomes is the run's
	was := ui.Outcomes()
	t.Cleanup(func() { ui.SwapOutcomes(was) })
	bare := []ui.Outcome{{Name: "hub", Result: ui.ResultRefused}, {Name: "builder", Result: ui.ResultStopped}}
	for _, c := range []struct {
		name string
		told []ui.Outcome
		code int
		want reasons.Token
	}{
		{"hub", nil, 5, reasons.CauseRefused},
		{"hub", nil, 77, reasons.CauseFailed},
		{"", bare, 5, reasons.CauseRefused},
		{"", bare, 0, reasons.CauseFailed},
	} {
		ui.SwapOutcomes(c.told)
		got := outcomesOf(asking{verb: names.Park}, c.name, c.code, "")
		if len(got) == 0 || got[0].Reason != c.want {
			t.Errorf("a run of %q told %+v exiting %d answers %+v, want the reason %q", c.name, c.told, c.code, got, c.want)
		}
		if len(got) == 2 && got[1].Reason != "" {
			t.Errorf("an agent that stopped has the reason %q", got[1].Reason)
		}
	}
	if bare[0].Reason != "" {
		t.Error("the run's own outcomes were written over")
	}
}

// A line the tree refuses before its command runs, a flag it does not have or
// an argument too few, answers --json as any other run does: one object, no
// agent in it, the reason usage, or no_name where the agent it needs is not
// named. One that did not ask for --json, or whose --json is past a --, has
// nothing on stdout.
//
// What it costs when this fails: a script with a typo in it parses an empty
// stdout, and fails on that and not on the line skein would have told it of.
func TestALineTheTreeRefusesAnswersInJSON(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for _, line := range []string{
		"agent pause hub --nope --json", "agent pause --json --nope hub", "agent pause --json", "agent send --json=true", "fleet start --json --nope",
		"agent start a b c --json --account", "agent run --json",
	} {
		out, errOut, code := runStreams(t, strings.Fields(line))
		want := string(reasons.CauseUsage)
		if line == "agent pause --json" || line == "agent send --json=true" {
			want = string(reasons.CauseNoName)
		}
		var d agentDoc
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Errorf("%s: exit %d, stdout is no one object: %v\n%s\nstderr:\n%s", line, code, err, out, errOut)
			continue
		}
		if code != 2 || d.Ending.Code != 2 || len(d.Agents) != 0 || d.Reason == nil || *d.Reason != want || !strings.Contains(errOut, "reason: "+want) {
			t.Errorf("%s: exit %d answered %+v\nstderr:\n%s", line, code, d, errOut)
		}
	}
	for _, line := range []string{"agent pause", "agent pause --nope", "agent send -- --json", "agent --json --nope"} {
		if out, _, code := runStreams(t, strings.Fields(line)); code != 2 || out != "" {
			t.Errorf("%s: exit %d, stdout %q, want usage and nothing on stdout", line, code, out)
		}
	}
}

// agent diff answers as an agent's verb does, with the diff it read under a
// key of its own: here one no start recorded a config for, which is not ready
// (exit 4) and never the same.
//
// What it costs when this fails: a script that reads every agent's verb by
// one shape finds another for this one, or loses the changes.
func TestADiffAnswersAsAnAgentsVerb(t *testing.T) { // it swaps os.Args and the process's streams, as the binary has them
	t.Setenv("XDG_CONFIG_HOME", isolate.TempDir(t))
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	roster := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/acme\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runStreams(t, []string{"agent", "diff", "builder", "--json", "--file", roster})
	var d struct {
		agentDoc
		Diff struct{ Agent, Unread string } `json:"diff"`
	}
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("stdout is no one object: %v\n%s\nstderr:\n%s", err, out, errOut)
	}
	if code != 4 || d.Fleet != "acme" || len(d.Agents) != 1 || d.Agents[0].Name != "builder" || d.Agents[0].Result != ui.ResultRefused || d.Agents[0].Reason == nil ||
		d.Diff.Agent != "builder" || d.Diff.Unread == "" {
		t.Errorf("exit %d answered\n%s\nstderr:\n%s", code, out, errOut)
	}
}

// Every agent's verb takes --json, and its answer is the one object on
// stdout, the person's lines on stderr, and the exit the text form's: a park
// with no roster to read names the agent, refused, a dry run's too.
//
// What it costs when this fails: a script parses a page of a person's
// lines, or the exit code says one thing and the object another.
func TestAnAgentsVerbAnswersOnStdoutAlone(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for _, dry := range []string{"--dry-run=false", "--dry-run"} {
		out, errOut, code := runStreams(t, []string{"agent", "pause", "hub", dry, "--json", "--file", "no-such-roster.toml"})
		var d agentDoc
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Fatalf("stdout is no one object: %v\n%s\nstderr:\n%s", err, out, errOut)
		}
		if code == 0 || d.Ending.Code != code || len(d.Agents) != 1 || d.Agents[0].Name != "hub" || d.Agents[0].Result != ui.ResultRefused ||
			d.Reason == nil || d.Agents[0].Reason == nil || *d.Agents[0].Reason != *d.Reason {
			t.Errorf("%s: exit %d answered %+v\nstdout:\n%s\nstderr:\n%s", dry, code, d, out, errOut)
		}
		if !strings.Contains(errOut, "reason: ") {
			t.Errorf("the person's lines and the reason line are not on stderr:\n%s", errOut)
		}
	}
}
