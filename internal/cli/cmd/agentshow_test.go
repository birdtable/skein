package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// clocks are the times of day agent show prints, which move with each run.
var clocks = regexp.MustCompile(`\b(\d{1,2} [A-Z][a-z]{2} )?\d{2}:\d{2}\b`)

// shown is acme's fleet with builder-2 started an hour ago, and two calls in
// its session since: the roster's file, and the folders that move with a run.
func shown(t *testing.T) (file string, moves []string) {
	t.Helper()
	file = acme(t)
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	d, now := envDirs(t), time.Now().UTC()
	if err := ledger.Append(d, ledger.Line{At: now.Add(-time.Hour), Project: "acme", Agent: "builder-2", Action: ledger.Started, Reason: "declared, not running"}); err != nil {
		t.Fatal(err)
	}
	const id = "11111111-1111-4111-8111-111111111112"
	at := func(ago time.Duration) string { return now.Add(-ago).Format(time.RFC3339) }
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	dir := filepath.Join(d.Data, "acme", "agents", "builder-2")
	steps := []string{
		`{"sessionId":"` + id + `","type":"assistant","timestamp":"` + at(20*time.Minute) + `","message":{"id":"m2","role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"cart.go"}}],"usage":{"input_tokens":121700,"output_tokens":5}}}`,
		`{"sessionId":"` + id + `","type":"user","timestamp":"` + at(20*time.Minute) + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`,
		`{"sessionId":"` + id + `","type":"assistant","timestamp":"` + at(10*time.Minute) + `","message":{"id":"m3","role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"go test ./cart"}}],"usage":{"input_tokens":121700,"output_tokens":5}}}`,
	}
	if err := os.WriteFile(transcript.Path(home, dir, id), []byte(strings.Join(steps, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return file, append(stateRoot(t), d.Data, home, filepath.Dir(file))
}

// agent show, held by golden files over the made-up fleet acme: the status
// line, the facts line, the config with its sources and the session's last
// calls, and the same as JSON.
//
// What it costs when this fails: a person asks what one agent does and is told
// a part of it, or a script reads a shape that moved.
func TestGoldenAgentShow(t *testing.T) { //nolint:paralleltest // serial: shown sets the environment and swaps the package's seams
	file, moves := shown(t)
	o := ConfigOptions{File: file, Agent: "builder-2"}
	out, code := capture(t, func() int { return AgentShow(t.Context(), envDirs(t), o) })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	golden(t, "agent-show.txt", clocks.ReplaceAllString(scrub(out, moves...), "<at>"))

	o.JSON = true
	out, code = capture(t, func() int { return AgentShow(t.Context(), envDirs(t), o) })
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("--json: exit %d:\n%s", code, out)
	}
	golden(t, "agent-show.json", clocks.ReplaceAllString(scrub(out, moves...), "<at>"))
}

// Where the session list can't be read, agent show says the status is unread,
// never that the agent is off, still shows the config and the session's last
// calls, and ends failed (R5).
//
// What it costs when this fails: an agent at work reads as stopped, and a
// person starts it again.
func TestAgentShowSaysAnUnreadStatusAndShowsTheRest(t *testing.T) {
	file, _ := shown(t)
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	o := ConfigOptions{File: file, Agent: "builder-2"}
	out, code := capture(t, func() int { return AgentShow(t.Context(), envDirs(t), o) })
	if code != ending.Code(ending.Failed) {
		t.Errorf("exit %d, want failed", code)
	}
	says(t, "the rest", out, "kind builder", "go test ./cart", "unread")
	if strings.Contains(out, "not running") {
		t.Errorf("an unread status says the agent is off:\n%s", out)
	}
	o.JSON = true
	out, code = capture(t, func() int { return AgentShow(t.Context(), envDirs(t), o) })
	var s AgentShown
	if err := json.Unmarshal([]byte(out), &s); err != nil || code != ending.Code(ending.Failed) || s.StatusUnread == "" || len(s.Log) != 2 {
		t.Errorf("--json: exit %d, %v, unread %q, log %v", code, err, s.StatusUnread, s.Log)
	}
}

// An agent the list was read without is said not running, with no time it is
// up since, and one the roster lacks is a usage error.
//
// What it costs when this fails: a stopped agent shows its last start as if it
// were still up.
func TestAgentShowOfAnAgentThatIsOff(t *testing.T) { //nolint:paralleltest // serial: shown sets the environment and swaps the package's seams
	file, _ := shown(t)
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	if err := os.WriteFile(filepath.Join(home, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(home, "sessions")); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Append(envDirs(t), ledger.Line{At: time.Now().UTC(), Project: "acme", Agent: "builder-2", Action: ledger.Closed, Reason: "asked"}); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int {
		return AgentShow(t.Context(), envDirs(t), ConfigOptions{File: file, Agent: "builder-2"})
	})
	if code != 0 {
		t.Errorf("exit %d:\n%s", code, out)
	}
	says(t, "off", out, "not running")
	if strings.Contains(out, "up since") {
		t.Errorf("an agent that is off is up since a time:\n%s", out)
	}
	out, code = capture(t, func() int {
		return AgentShow(t.Context(), envDirs(t), ConfigOptions{File: file, Agent: "builder-9"})
	})
	if code != ending.Code(ending.Usage) {
		t.Errorf("an agent the roster lacks: exit %d:\n%s", code, out)
	}
}

// agent brief is the brief a start gives the agent, held by a golden file over
// acme, and its --json holds the same text.
//
// What it costs when this fails: a person reads a brief no agent is given.
func TestGoldenAgentBrief(t *testing.T) { //nolint:paralleltest // serial: shown sets the environment and swaps the package's seams
	file, moves := shown(t)
	o := FloorOptions{File: file, Agent: "builder-2"}
	text, code := capture(t, func() int { return AgentBrief(t.Context(), envDirs(t), o) })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, text)
	}
	golden(t, "agent-brief.txt", clocks.ReplaceAllString(scrub(text, moves...), "<at>"))

	o.JSON = true
	out, code := capture(t, func() int { return AgentBrief(t.Context(), envDirs(t), o) })
	var b BriefShown
	if err := json.Unmarshal([]byte(out), &b); err != nil || code != 0 || b.Fleet != "acme" || b.Agent != "builder-2" || strings.TrimSpace(b.Brief) != strings.TrimSpace(text) {
		t.Errorf("--json: exit %d, %v:\n%s", code, err, out)
	}
	if out, code := capture(t, func() int { return AgentBrief(t.Context(), envDirs(t), FloorOptions{File: file, Agent: "builder-9"}) }); code != ending.Code(ending.Usage) {
		t.Errorf("an agent the roster lacks: exit %d:\n%s", code, out)
	}
}
