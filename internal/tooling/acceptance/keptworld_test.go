package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// keptShare is the most of a live send's time a send from the kept world
// may take, as a share: a ratio of two runs on one machine holds at any
// load, where a time in milliseconds does not (a send from the kept world
// took 112 ms at load 15 and 318 ms at load 47, read live 307 and 661).
const keptShare = 0.6

// answerWithin is the most a status or a send may take over the roster at
// any load, the kept world's or not, at its fastest of five: the time a
// person waits for an answer at a terminal.
const answerWithin = 2 * time.Second

// fastest is the least of five runs' times of args, with the last run's
// result: a slow run on a loaded machine is the machine's, five are the
// command's.
func fastest(run func(args ...string) clitest.Result, args ...string) (time.Duration, clitest.Result) {
	least := time.Duration(1<<63 - 1)
	var r clitest.Result
	for range 5 {
		began := time.Now()
		r = run(args...)
		least = min(least, time.Since(began))
	}
	return least, r
}

// Through the binary, over a roster of 31 agents each with a folder in
// skein's state: while the Engine's worker runs, a send plans from the
// world its last round kept and says how old it is, and a status says the
// agents' folders as the Engine weighed them. With the kept world gone the
// send reads everything itself, plans the same, and takes longer: a send
// from the kept world takes at most keptShare of it, and every send and
// status answers within answerWithin.
//
// What it costs when this fails: every send and status on a machine with
// many agents takes seconds (a send 1.7 s, a status 2.8 s, on a Mac with
// 28), or a send plans from a world the worker read too long ago.
func TestSendAndStatusAnswerFromWhatTheEngineKept(t *testing.T) {
	t.Parallel()
	run, kept, w := keptFleet(t)
	took, r := fastest(run, "send", "agent07", "the tests are green")
	if !strings.Contains(r.Out(), "what runs, as the Engine's worker read it") {
		t.Fatalf("a send with the world kept read it live: exit %d:\n%s", r.Code, r.Out())
	}
	fromKept, keptTook := withoutAge(r.Out()), took
	t.Logf("send from the kept world: %s at its fastest of five", took)
	within(t, "a send from the kept world", took)
	took, r = fastest(run, "status")
	t.Logf("status: %s at its fastest of five", took)
	within(t, "status", took)
	if strings.Contains(r.Out(), "scratch and tmp: not read") || !strings.Contains(r.Out(), "weighed") {
		t.Errorf("status did not say the agents' folders as the Engine weighed them:\n%s", r.Out())
	}
	if !strings.Contains(firstLine(r.Stdout), "the fleet, as the Engine read it") {
		t.Errorf("status did not say first that it answered from the Engine's reading:\n%s", r.Out())
	}
	if r := run("status", "--json"); !strings.Contains(r.Stdout, `"reading": {`) || strings.Contains(r.Stdout, "as the Engine read it") {
		t.Errorf("status --json carries no reading it answered from, or says its line among the JSON: exit %d:\n%s", r.Code, r.Out())
	}
	w.Stop()

	// with no worker the reading ages: past spec.ReadingStaleAfter status
	// says so first and reads live, and a send no longer plans from it
	each := time.NewTicker(time.Second)
	defer each.Stop()
	for end := time.Now().Add(30 * time.Second); ; <-each.C {
		r := run("status")
		if strings.Contains(firstLine(r.Stdout), "old, past 15s: read live") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("status never said the Engine's reading was stale within 30s of the worker's stop:\n%s", r.Out())
		}
	}
	stale(t, kept, time.Minute)
	if r := run("send", "agent07", "the tests are green"); strings.Contains(r.Out(), "as the Engine's worker read it") || withoutAge(r.Out()) != fromKept {
		t.Errorf("a send with the world kept a minute ago planned\n%s\nwant it read live:\n%s", r.Out(), fromKept)
	}
	if err := os.Remove(kept); err != nil {
		t.Fatal(err)
	}
	took, r = fastest(run, "send", "agent07", "the tests are green")
	t.Logf("send read live: %s at its fastest of five", took)
	within(t, "a send read live", took)
	if strings.Contains(r.Out(), "as the Engine's worker read it") || withoutAge(r.Out()) != fromKept {
		t.Errorf("a send with no world kept planned\n%s\nwant it read live and planned as from the kept world:\n%s", r.Out(), fromKept)
	}
	if float64(keptTook) > keptShare*float64(took) {
		t.Errorf("a send from the kept world took %s at its fastest of five, and read live %s: want at most %.0f%% of it", keptTook, took, keptShare*100)
	}
}

// within fails t where what took longer than answerWithin.
func within(t *testing.T, what string, took time.Duration) {
	t.Helper()
	if took > answerWithin {
		t.Errorf("%s took %s at its fastest of five, want under %s at any load", what, took, answerWithin)
	}
}

// withoutAge is a command's output without the line that says how old its
// kept world was.
func withoutAge(out string) string {
	var keep []string
	for l := range strings.SplitSeq(out, "\n") {
		if !strings.Contains(l, "as the Engine's worker read it") {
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

// firstLine is s up to its first newline.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// keptFleet is a machine with the roster of builder and 30 on-demand
// agents, each with a folder in skein's state, and the Engine's worker on
// its fleet, once that worker has kept a world and weighed the folders:
// how to run skein there, the kept world's file and the worker.
func keptFleet(t *testing.T) (func(args ...string) clitest.Result, string, *clitest.Process) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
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
		name := "builder"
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
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	cache := filepath.Join(env["XDG_CACHE_HOME"], "skein", "tidy") // skein's cache folder, the case's own
	kept, weighed := filepath.Join(cache, "observed.json"), filepath.Join(cache, "agents-disk.json")
	w := clitest.Start(t, dir, env, "engine", "worker", "--apply", "--fleet", roster)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for _, f := range []string{kept, weighed} {
		for end := time.Now().Add(30 * time.Second); ; <-tick.C {
			if _, err := os.Stat(f); err == nil {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("the Engine wrote no %s within 30s:\n%s", filepath.Base(f), w.Out())
			}
		}
	}
	return run, kept, w
}
