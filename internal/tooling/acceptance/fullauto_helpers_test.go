package acceptance

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// leadFleet is the project tidy with a lead, a builder that reports to it, the agents more names
// (whole lines of the roster's agents), a cap of 3 and sweep's lines under [sweep], each agent's
// folder pushed and the machine set up. It gives the roster's path and its text, and the agents'
// folder.
func leadFleet(t *testing.T, dir string, env map[string]string, run func(...string) clitest.Result, more, sweep string) (roster, body, agents string) {
	t.Helper()
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster = filepath.Join(dir, "skein.toml")
	lines := `lead    = { kind = "builder", repo = "me/tidy" }` + "\n" + `builder = { kind = "builder", reports_to = "lead", repo = "me/tidy" }`
	if more != "" {
		lines += "\n" + more
	}
	body = strings.Replace(readFile(roster), `builder = { kind = "builder", repo = "me/tidy" }`, lines, 1)
	body = strings.Replace(body, "cap      = 1", "cap      = 3", 1) + "\n[sweep]\n" + sweep
	if err := os.WriteFile(roster, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	agents = filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	for _, a := range []string{"lead", "builder", "helper"} {
		if a != "helper" || strings.Contains(more, "helper") {
			pushed(t, filepath.Join(agents, a))
		}
	}
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	return roster, body, agents
}

// pauseFor waits d, or fails t when its context ends first.
func pauseFor(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	case <-time.After(d):
	}
}

// upApplied applies a round. A start that cannot read the machine's claude command lines in time
// launches nothing and says so (R4), so it is asked again, for up to a minute.
func upApplied(t *testing.T, run func(...string) clitest.Result) clitest.Result {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; pauseFor(t, time.Second) {
		r := run("up", "--apply")
		if r.Code == 0 && !strings.Contains(r.Out(), "the machine's claude command lines") || time.Now().After(deadline) {
			return r
		}
	}
}

// editList rewrites the fake claude's list, keeping each entry each gives true, as each left it.
func editList(t *testing.T, env map[string]string, each func(e map[string]any) bool) {
	t.Helper()
	list := filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json")
	var es []map[string]any
	if err := json.Unmarshal([]byte(readFile(list)), &es); err != nil {
		t.Fatal(err)
	}
	kept := []map[string]any{}
	for _, e := range es {
		if each(e) {
			kept = append(kept, e)
		}
	}
	b, err := json.Marshal(kept)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, list, string(b))
}

// downByItself ends agent's process as if it had gone down by itself: its pane's status, and
// Claude's list without it.
func downByItself(t *testing.T, env map[string]string, agent, folder string) {
	t.Helper()
	writeFile(t, filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", "tidy_"+agent, "dead"), "1\n")
	editList(t, env, func(e map[string]any) bool { return e["cwd"] != folder })
}

// engineOwns hands tidy's roster to the Engine for the rest of t.
func engineOwns(t *testing.T, env map[string]string, roster string) engineclient.Client {
	t.Helper()
	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	if _, err := engine.Own(t.Context(), spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = engine.LetGo(context.WithoutCancel(t.Context()), "tidy") })
	return engine
}

// noticesWhere is how many of tidy's open notices match, read every 200ms until one does or
// within passes.
func noticesWhere(t *testing.T, engine engineclient.Client, within time.Duration, match func(spec.Notice) bool) int {
	t.Helper()
	for end := time.Now().Add(within); ; pauseFor(t, 200*time.Millisecond) {
		rows, err := engine.OpenNotices(t.Context(), "tidy")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, row := range rows {
			if match(row) {
				n++
			}
		}
		if n > 0 || time.Now().After(end) {
			return n
		}
	}
}
