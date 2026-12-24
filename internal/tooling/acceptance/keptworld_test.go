package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Through the binary, over a roster of 31 agents each with a folder in
// skein's state: while the Engine's worker runs, a send plans from the
// world its last round kept and says how old it is, skein agent says
// the same of its reading, and a status of a fleet with an agent up says the
// agents' folders as the Engine weighed them. With the kept world stale or
// gone the send reads everything itself. The test judges which
// world each command read, said in its output, and never how long it took:
// the time of a send from the kept world is held by the gate member
// kept-p50 (keptp50_test.go), where a bar can be measured.
//
// What it costs when this fails: every send and status on a machine with
// many agents reads the whole fleet itself and takes seconds (a send 1.7 s,
// a status 2.8 s, on a Mac with 28), or a send plans from a world the
// worker read too long ago.
func TestSendAndStatusAnswerFromWhatTheEngineKept(t *testing.T) {
	t.Parallel()
	run, _, kept := keptFleet(t)
	r := run("agent", "send", "agent07", "the tests are green", "--dry-run")
	if !strings.Contains(r.Out(), "what runs, as the Engine read it") {
		t.Fatalf("a send with the world kept read it live: exit %d:\n%s", r.Code, r.Out())
	}
	fromKept := withoutAge(r.Out())
	// nothing runs, so fleet show is one line, and skein agent draws the agents
	r = run("agent")
	if !strings.Contains(firstLine(r.Stdout), "the fleet, as the Engine read it") {
		t.Errorf("skein agent did not say first that it answered from the Engine's reading:\n%s", r.Out())
	}
	if r := run("fleet", "show", "--json"); !strings.Contains(r.Stdout, `"reading": {`) || strings.Contains(r.Stdout, "as the Engine read it") {
		t.Errorf("status --json carries no reading it answered from, or says its line among the JSON: exit %d:\n%s", r.Code, r.Out())
	}
	// no hook answers the stand-down, so an agent that runs is left running
	if r := run("fleet", "stop", "--apply", "--wait", "1s"); r.Code != 0 && r.Code != ending.Code(ending.Refused) {
		t.Fatalf("fleet stop --apply: exit %d:\n%s", r.Code, r.Out())
	}

	// with no worker the reading ages: past spec.ReadingStaleAfter skein
	// agent says so first and reads live, and a send no longer plans from it
	each := time.NewTicker(time.Second)
	defer each.Stop()
	for end := time.Now().Add(30 * time.Second); ; <-each.C {
		r := run("agent")
		if strings.Contains(firstLine(r.Stdout), "old, past 15s: read live") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("skein agent never said the Engine's reading was stale within 30s of the fleet's down:\n%s", r.Out())
		}
	}
	// past the 2 minutes the Engine's agent rows can vouch for a world
	// (loop.KeptStill), however long the case took to get here
	stale(t, kept, 3*time.Minute)
	const held = "held down by skein fleet stop" // the stop's, which the world kept before it lacks
	if strings.Contains(fromKept, held) {
		t.Fatalf("the plan from the kept world already says %q:\n%s", held, fromKept)
	}
	r = run("agent", "send", "agent07", "the tests are green", "--dry-run")
	if strings.Contains(r.Out(), "as the Engine read it") || !strings.Contains(r.Out(), held) {
		t.Errorf("a send with the world kept 3 minutes ago planned\n%s\nwant it read live, saying %q", r.Out(), held)
	}
	live := withoutAge(r.Out())
	if err := os.Remove(kept); err != nil {
		t.Fatal(err)
	}
	r = run("agent", "send", "agent07", "the tests are green", "--dry-run")
	if strings.Contains(r.Out(), "as the Engine read it") || withoutAge(r.Out()) != live {
		t.Errorf("a send with no world kept planned\n%s\nwant it read live and planned as with the stale world:\n%s", r.Out(), live)
	}

	// an agent up, so fleet show says its machine's lines too
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "show"); strings.Contains(r.Out(), "scratch and tmp: not read") || !strings.Contains(r.Out(), "weighed") {
		t.Errorf("status did not say the agents' folders as the Engine weighed them:\n%s", r.Out())
	}
}

// withoutAge is a command's output without the line that says how old its
// kept world was.
func withoutAge(out string) string {
	var keep []string
	for l := range strings.SplitSeq(out, "\n") {
		if !strings.Contains(l, "as the Engine read it") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// stale moves the time the world at path was kept back by ago.
func stale(t *testing.T, path string, ago time.Duration) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var w map[string]any
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	w["at"] = time.Now().Add(-ago).UTC().Format(time.RFC3339Nano)
	if b, err = json.Marshal(w); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// firstLine is s up to its first newline, the count line a command opens on left out.
func firstLine(s string) string {
	line, _, _ := strings.Cut(parityCount.ReplaceAllString(s, ""), "\n")
	return line
}

// keptFleet is a machine with the roster of builder and 30 on-demand
// agents, each with a folder in skein's state, handed to the Engine, once
// its worker has kept a world a send plans from and weighed the folders: how
// to run skein there, the environment it runs in, and the kept world's file.
// The first round's world is not that one: the worker says who orchestrates the fleet and what it was
// given after it, each a ledger line, which the next round's world has read.
func keptFleet(t *testing.T) (func(args ...string) clitest.Result, map[string]string, string) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	var more strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&more, "agent%02d = { kind = \"builder\", repo = \"me/tidy\", start = \"on-demand\" }\n", i)
	}
	line := `repo = "me/tidy" }` + "\n"
	grown := strings.Replace(string(b), line, `repo = "me/tidy", start = "on-demand" }`+"\n"+more.String(), 1)
	if err := os.WriteFile(roster, []byte(grown), 0o600); err != nil || grown == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	agents := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents")
	for i := range 31 {
		name := "builder-1"
		if i > 0 {
			name = fmt.Sprintf("agent%02d", i)
		}
		f := filepath.Join(agents, name, "scratch", "notes.md")
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(strings.Repeat("x", 4096)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	cache := filepath.Join(env["XDG_CACHE_HOME"], "skein", "tidy") // skein's cache folder, the case's own
	kept, weighed := filepath.Join(cache, "observed.json"), filepath.Join(cache, "agents-disk.json")
	log := keptByTheEngine(t, dir, env, run)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for what, ok := range map[string]func() bool{
		"weighed the agents' folders":        func() bool { _, err := os.Stat(weighed); return err == nil },
		"kept a world level with the ledger": func() bool { return levelWith(kept, enginetest.Ledger(t, env, "tidy")) },
	} {
		for end := time.Now().Add(30 * time.Second); !ok(); <-tick.C {
			if time.Now().After(end) {
				t.Fatalf("the Engine had not %s within 30s:\n%s\nthe ledger:\n%s", what, log(), enginetest.Ledger(t, env, "tidy"))
			}
		}
	}
	return run, env, kept
}

// levelWith is whether the world kept at path was read with every line of
// ledger that is not a watch's own, a send planning from no other, the
// line of what the fleet was given among them: the first round writes that
// one last, and its world is level with the ledger until it does.
func levelWith(path, ledger string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var world struct {
		Lines int `json:"lines"`
	}
	lines := strings.Split(strings.TrimSpace(ledger), "\n")
	if json.Unmarshal(b, &world) != nil || world.Lines > len(lines) {
		return false
	}
	given := false
	for i, l := range lines {
		var line struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(l), &line) != nil {
			return false
		}
		if i < world.Lines {
			given = given || line.Action == spec.LedgerGiven
		} else if line.Action != spec.LedgerWatch {
			return false
		}
	}
	return given
}
