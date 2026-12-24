package acceptance

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// agentJSONFlagRows are the agents' verbs run with --json in a folder with
// no roster: each answers one object on stdout, naming the agent where the
// run was of one (a list of held notes is of none), and exits as its text form does, not ready. up with
// --apply is upFlagRows'.
var agentJSONFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed table the tests read
	agentJSONRow(`"agents": []`, "agent", "run", "reviewer", "read the diff", "--json", "--dry-run"),
	agentJSONRow(`"result": "not_stopped"`, "agent", "stop", "builder", "--json", "--dry-run"),
	agentJSONRow(`"agents": []`, "fleet", "stop", "--json", "--dry-run"),
	agentJSONRow(`"result": "refused"`, "agent", "pause", "builder", "--json", "--dry-run"),
	agentJSONRow(`"result": "refused"`, "agent", "send", "builder", "ticket 41 is yours", "--json", "--dry-run"),
	agentJSONRow(`"agents": []`, "agent", "send", "--held", "builder", "--json", "--dry-run"),
}

// agentJSONRow is the row of args, whose answer says agents.
func agentJSONRow(agents string, args ...string) flagRow {
	return flagRow{
		name: strings.Join(args, " ") + " with no roster answers one object", args: args, flags: []string{"--json"},
		code: ending.Code(ending.NotReady), stdout: []string{agents, `"reason": "not_ready"`, `"word": "not ready"`}, stderr: []string{"no skein.toml in", "reason: not_ready"},
	}
}

// Each of the agents' verbs takes --json through the binary, in parallel.
//
// What it costs when this fails: a script that asks for the machine's form
// is told of an unknown flag, or reads a person's lines on stdout.
func TestTheAgentsVerbsAnswerInJSON(t *testing.T) {
	t.Parallel()
	runFlagRows(t, agentJSONFlagRows)
}

// start --apply --json starts the agent, as start --apply does, and its
// stdout is one object that says so: the fleet, the agent started with no
// reason, and the run done. The person's lines are on stderr.
//
// What it costs when this fails: a script starts an agent and reads that it
// did not, or parses a page of a person's lines.
func TestAnAppliedStartAsJSONSaysTheAgentStarted(t *testing.T) {
	t.Parallel()
	env, run, _ := startMachine(t)
	r := run("agent", "start", "builder-1", "--apply", "--json")
	var got struct {
		Fleet  string `json:"fleet"`
		Agents []struct {
			Name   string  `json:"name"`
			Result string  `json:"result"`
			Reason *string `json:"reason"`
		} `json:"agents"`
		Ending struct {
			Word string `json:"word"`
			Code int    `json:"code"`
		} `json:"ending"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &got); err != nil {
		t.Fatalf("start --apply --json: exit %d, stdout is no one object: %v\n%s", r.Code, err, r.Out())
	}
	if r.Code != 0 || got.Fleet != "tidy" || got.Ending.Word != ending.Done || got.Ending.Code != 0 ||
		len(got.Agents) != 1 || got.Agents[0].Name != "builder-1" || got.Agents[0].Result != "started" || got.Agents[0].Reason != nil {
		t.Errorf("start --apply --json: exit %d, want builder-1 started in tidy:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); !strings.Contains(c, "new-session -d -s tidy_builder-1") {
		t.Errorf("no session was started:\n%s", c)
	}
}
