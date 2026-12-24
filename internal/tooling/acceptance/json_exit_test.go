package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// jsonForm is what a dry run's --json says, of what its text prints: under plan, each action's
// agent, verb and reason, and the warnings.
type jsonForm struct {
	Plan *struct {
		Actions []struct {
			Do, Agent, Reason, Finding string
		}
		Warnings []string
	}
}

// actionVerbs are the words a plan's text opens an action's line with.
func actionVerbs() []string {
	return []string{"agent", "start", "resume", "restart", "sleep", "park", "queued", "wait", "refused", "blocked", "leave", "clone", "worktree", "include", "arm", "move"}
}

// textActions is each line of text that names an action on one of agents: its verb and agent,
// as "verb agent", with the line. A line that names no agent (an end line, a count) is none.
func textActions(text string, agents []string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "would" {
			f = f[1:]
		}
		if len(f) < 2 || !slices.Contains(actionVerbs(), f[0]) {
			continue
		}
		agent := f[1]
		if f[0] == "queued" && len(f) > 2 { // "queued 1st   hub"
			agent = f[2]
		}
		if len(f) > 2 && (f[2] == "is" || f[2] == "was") {
			continue // start's one sentence for a held start, "refused  hub is queued 1st: …", which names its verb in the sentence
		}
		if slices.Contains(agents, agent) {
			out[f[0]+" "+agent] = line
		}
	}
	return out
}

// differences is each fact one form holds and the other does not, and a different exit: an
// action in the JSON with no text line naming its agent, verb and reason; a warning in one form
// alone; an action line in the text that is no action of the JSON.
func differences(t *testing.T, text, js clitest.Result, agents []string) []string {
	t.Helper()
	// each run has temp folders of its own (git's insteadOf among them), which a reason may
	// name: one placeholder for any, so the two runs compare by what they say
	tmp := regexp.MustCompile(regexp.QuoteMeta(filepath.Dir(t.TempDir())) + `/\d{3}`)
	text.Stdout, text.Stderr = tmp.ReplaceAllString(text.Stdout, "<tmp>"), tmp.ReplaceAllString(text.Stderr, "<tmp>")
	js.Stdout = tmp.ReplaceAllString(js.Stdout, "<tmp>")
	var out []string
	if text.Code != js.Code {
		out = append(out, fmt.Sprintf("exit %d as text, %d as --json", text.Code, js.Code))
	}
	var form jsonForm
	if err := json.Unmarshal([]byte(js.Stdout), &form); err != nil {
		return append(out, fmt.Sprintf("--json is no JSON: %v: %s", err, js.Out()))
	}
	if form.Plan == nil {
		return append(out, "--json holds no plan: "+js.Out())
	}
	j := form.Plan
	lines := strings.Split(text.Out(), "\n")
	inJSON := map[string]bool{}
	for _, a := range j.Actions {
		inJSON[a.Do+" "+a.Agent] = true
		if !onText(lines, a.Do, a.Agent, a.Reason, a.Finding) {
			out = append(out, fmt.Sprintf("the JSON's %s %s (%s) is on no line of the text", a.Do, a.Agent, a.Reason))
		}
	}
	j.Warnings = ui.Fold(j.Warnings) // the text folds those that say the same
	for _, w := range j.Warnings {
		if !strings.Contains(text.Out(), "warning: "+w) {
			out = append(out, "the JSON's warning is not in the text: "+w)
		}
	}
	for _, l := range lines {
		if w, ok := strings.CutPrefix(strings.TrimSpace(l), "warning: "); ok && !slices.Contains(j.Warnings, w) {
			out = append(out, "the text's warning is not in the JSON: "+w)
		}
	}
	for key, line := range textActions(text.Out(), agents) {
		if !inJSON[key] {
			out = append(out, fmt.Sprintf("the text's %q is no action of the JSON", strings.TrimSpace(line)))
		}
	}
	slices.Sort(out)
	return out
}

// onText is whether the text says an action of the JSON: a line with its agent, verb and
// reason; or, for a start an access finding holds back, the finding's own line with the reason,
// printed once, and a line with the agent and verb that points to it, "see <finding>" (a hundred starts held by one login are one finding and a hundred short lines).
func onText(lines []string, do, agent, reason, finding string) bool {
	names := func(l string) bool { // start's one sentence ends its verb on a colon, "hub would be queued: …"
		f := strings.Fields(strings.ReplaceAll(l, ": ", " "))
		return slices.Contains(f, agent) && slices.Contains(f, do)
	}
	if finding == "" {
		return slices.ContainsFunc(lines, func(l string) bool { return names(l) && strings.Contains(l, reason) })
	}
	return slices.ContainsFunc(lines, func(l string) bool {
		f := strings.Fields(l)
		return len(f) > 0 && f[0] == "finding" && strings.Contains(l, reason)
	}) && slices.ContainsFunc(lines, func(l string) bool { return names(l) && strings.Contains(l, "see "+finding) })
}

// jsonFixture is a fleet for TestAMovedCommandsJSONNamesWhatItsTextPrints: its runner, the agent
// start is asked for, and the roster's agents.
type jsonFixture struct {
	run    func(args ...string) clitest.Result
	start  string
	agents []string
}

// declared is heldAndDeclared, the builder running and the hub declared, with change made to
// it: the acme fleet, and from it the queued, the refused and the blind one.
func declared(t *testing.T, change func(dir string, env map[string]string)) jsonFixture {
	t.Helper()
	dir, env, run := heldAndDeclared(t)
	if change != nil {
		change(dir, env)
	}
	return jsonFixture{run: run, start: "hub", agents: []string{"builder-1", "hub"}}
}

// movingFleet is three agents in the fake superset in clone, builder running and e2e and hub
// parked, whose roster has just moved to session: plan and up name three moves.
func movingFleet(t *testing.T) jsonFixture {
	t.Helper()
	dir, _, run, _, agents := supersetFleetIn(t)
	for _, a := range []string{"e2e", "hub"} {
		pushed(t, filepath.Join(agents, a))
		if r := run("agent", "add", a, "--kind", "builder", "--apply"); r.Code != 0 {
			t.Fatalf("add %s: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	roster := filepath.Join(dir, "skein.toml")
	rewrite(t, roster, func(s string) string { return strings.Replace(s, "cap      = 1", "cap      = 3", 1) })
	if r := run("fleet", "start", "--apply"); r.Code != 0 {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	for _, a := range []string{"e2e", "hub"} {
		if r := run("agent", "pause", a, "--apply"); r.Code != 0 {
			t.Fatalf("park %s: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	rewrite(t, roster, func(s string) string { return s + "\n[superset]\nworkspaces = \"session\"\n" })
	return jsonFixture{run: run, start: "e2e", agents: []string{"builder-1", "e2e", "hub"}}
}

func rewrite(t *testing.T, file string, f func(string) string) {
	t.Helper()
	b, err := os.ReadFile(file) //nolint:gosec // the test's own roster
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(f(string(b))), 0o600); err != nil {
		t.Fatal(err)
	}
}

// knownJSONGaps are the rows whose forms differ on main, each with what differs, until the
// json_moves ticket flips them: fleet start's text prints the moves (fl.moves) and its
// --json holds plan.Plan alone; and agent start's text says a held-back start "would be refused"
// where its JSON says blocked. A known row that comes to agree is a failure too, so the list
// only shrinks.
var knownJSONGaps = map[string]string{
	"moves/fleet start":   "the moves are in the text alone",
	"refused/agent start": "the text says it would be refused; the JSON says blocked",
}

// A moved command's --json names what its text prints, and its code is the same: fleet start
// and agent start, each as a dry run's text and as --json, over five fleets (the acme one, one
// whose start is queued, one whose start is held back, one blind to Claude's list, and one whose
// roster moves its layout). Each action the JSON holds is on a line of the text with its agent,
// verb and reason, each action line of the text is an action of the JSON, a warning is in both
// or neither, and the two exit alike. The rows that differ on main are knownJSONGaps.
//
// What it costs when this fails: a script reads --json and is not told what a person reading
// the text is (a move, a warning), or reads one exit code where the text gives another.
func TestAMovedCommandsJSONNamesWhatItsTextPrints(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		fleet func(t *testing.T) jsonFixture
	}{
		{"acme", func(t *testing.T) jsonFixture { return declared(t, nil) }},
		{"queued", func(t *testing.T) jsonFixture {
			return declared(t, func(dir string, _ map[string]string) {
				rewrite(t, filepath.Join(dir, "skein.toml"), func(s string) string { return strings.Replace(s, "cap      = 3", "cap      = 1", 1) })
			})
		}},
		{"refused", func(t *testing.T) jsonFixture {
			return declared(t, func(_ string, env map[string]string) {
				if err := os.RemoveAll(filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "hub")); err != nil {
					t.Fatal(err)
				}
			})
		}},
		{"blind", func(t *testing.T) jsonFixture {
			return declared(t, func(_ string, env map[string]string) {
				if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-mode"), []byte("fail"), 0o600); err != nil {
					t.Fatal(err)
				}
			})
		}},
		{"moves", movingFleet},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := c.fleet(t)
			for _, cmd := range [][]string{{"fleet", "start", "-n"}, {"agent", "start", f.start, "-n"}} {
				row := c.name + "/" + cmd[0] + " " + cmd[1]
				diffs := differences(t, f.run(cmd...), f.run(append(slices.Clone(cmd), "--json")...), f.agents)
				known, isKnown := knownJSONGaps[row]
				switch {
				case isKnown && len(diffs) == 0:
					t.Errorf("%s: known to differ (%s), and the two forms agree now: take it off knownJSONGaps", row, known)
				case isKnown:
					t.Logf("%s, known: %s:\n  %s", row, known, strings.Join(diffs, "\n  "))
				case len(diffs) > 0:
					t.Errorf("%s: the text and --json differ:\n  %s", row, strings.Join(diffs, "\n  "))
				}
			}
		})
	}
}
