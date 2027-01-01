//go:build cgo

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// agentsProcess is the first argument of waitAsAgents's child.
const agentsProcess = "agents-process"

// waitAsAgents is the agentsProcess child: it writes its pid to file, a line,
// and waits until it is ended.
func waitAsAgents(t *testing.T, file string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	<-t.Context().Done()
}

// agentsRun starts the process every agent of a quiet fleet runs in, this
// binary run again, and is its pid. It is ended with the test.
func agentsRun(t *testing.T) int {
	t.Helper()
	file := filepath.Join(isolate.TempDir(t), "pid")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	ended := make(chan string, 1)
	go func() {
		code, out, err := testkit.Rerun(ctx, 1<<20, agentsProcess, file)
		ended <- fmt.Sprintf("code %d, %v:\n%s", code, err, out)
	}()
	for {
		if b, err := os.ReadFile(file); err == nil && strings.HasSuffix(string(b), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { cancel(); <-ended })
			return pid
		}
		select {
		case how := <-ended:
			cancel()
			t.Fatalf("the agents' process ended before it told its pid: %s", how)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// quietFleet is an Engine of its own with acme's loop inside, n agents of it
// up at their prompts and nothing going on, and a safety round every 10 s.
func quietFleet(t *testing.T, n int) (context.Context, engineclient.Client, *watched) {
	t.Helper()
	b, home := builtForRounds(t)
	conf := filepath.Join(foldersIn(t, envIn(t, home)).Config, "machine.toml")
	was, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, append(was, "\n[engine]\nsafety_round = \"10s\"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	pid := agentsRun(t)
	start, err := proc.Start(pid)
	if err != nil {
		t.Fatal(err)
	}
	roster := strings.Replace(noAgents(home), "cap = 1", "cap = "+strconv.Itoa(n+1), 1)
	var agents []string
	for i := range n {
		agent := fmt.Sprintf("builder-%d", i+1)
		agents = append(agents, agent)
		roster += agent + " = { kind = \"lead\", repo = \"me/acme\" }\n"
		pane := filepath.Join(home, "faketmux", "sessions", "acme_"+agent)
		if err := os.MkdirAll(pane, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"env": "", "dir": home + "\n", "argv": "claude\n", "pid": strconv.Itoa(pid) + "\n", "opt@skein-project": "acme", "opt@skein-agent": agent} {
			if err := os.WriteFile(filepath.Join(pane, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	p, err := b.Env("SKEIN_GH=/nonexistent/gh", "SKEIN_CSWAP_DIR="+filepath.Join(home, "no-switcher")).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	client := engineclient.AtSocket(stateIn(t, home))
	w := watchOn(t, stateIn(t, home), nil)
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	for i, agent := range agents {
		if err := client.PutBinding(ctx, spec.Binding{Schema: 2, Project: "acme", Agent: agent, SessionID: fmt.Sprintf("11111111-1111-4111-8111-%012d", i),
			PID: &pid, PIDStart: start, Source: "startup", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, client, w
}

// ranBeside is whether r ran while one of the questions asked was out, each a
// pair of times: when it was sent and when its answer was there.
func ranBeside(r spec.EngineRound, asked []time.Time) bool {
	began := r.At.Add(-time.Duration(r.WallMS * float64(time.Millisecond)))
	for i := 0; i+1 < len(asked); i += 2 {
		if !r.At.Before(asked[i]) && !began.After(asked[i+1]) {
			return true
		}
	}
	return false
}

// ledgerOf is acme's ledger, in the order of its chain.
func ledgerOf(ctx context.Context, t *testing.T, client engineclient.Client) []ledger.Line {
	t.Helper()
	var b bytes.Buffer
	if err := client.LedgerAfter(ctx, "acme", "", 0, &b); err != nil {
		t.Fatal(err)
	}
	var lines []ledger.Line
	for text := range bytes.Lines(b.Bytes()) {
		var l ledger.Line
		if err := json.Unmarshal(text, &l); err != nil {
			t.Fatalf("a ledger line that can't be read: %v: %s", err, text)
		}
		lines = append(lines, l)
	}
	return lines
}

// pastAnothersLine is whether r had a line of skein-database's own to read:
// one on the chain before r's line, or before the line of the round before,
// which may have come after that round had read.
func pastAnothersLine(r spec.EngineRound, chain []ledger.Line) bool {
	began := r.At.Add(-time.Duration(r.WallMS * float64(time.Millisecond)))
	own := slices.IndexFunc(chain, func(l ledger.Line) bool {
		return l.By != spec.DatabaseProgram && !l.At.Before(began) && !l.At.After(r.At)
	})
	for i, engines := own-1, 0; i >= 0 && engines < 2; i-- {
		if chain[i].By == spec.DatabaseProgram {
			return true
		}
		engines++
	}
	return false
}

// A round of a fleet where nothing changed asks its databases nothing, and
// writes nothing but its own line: what it knows is held from the round
// before, the line that round wrote with it, round after round, and with six
// agents as with two. A line skein-database adds itself, as its sweep does a
// minute after it starts, is read once.
//
// What it costs when this fails: a fleet at rest keeps two programs awake for
// answers they have, and the more agents it has the more, so skein takes the
// battery of a laptop on which nothing runs.
func TestAQuietRoundAsksWhatItKnowsOfNoDatabase(t *testing.T) {
	t.Parallel()
	const quiet = "the safety round" // a round nothing but the time brought about
	still := map[string]int64{"SealLine": 1}
	for _, n := range []int{2, 6} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			t.Parallel()
			ctx, client, w := quietFleet(t, n)
			// This test's own question reads the databases too, and a round that
			// ran beside it counts what it read: such a round is left out. It asks
			// over two safety rounds apart, and never in step with them,
			// so most rounds run beside no question; the Engine keeps them.
			var asked []time.Time
			for {
				select {
				case <-ctx.Done():
					w.tell("NO THREE QUIET ROUNDS")
					t.Fatalf("no three quiet rounds of %d agents: %v", n, ctx.Err())
				case <-time.After(25 * time.Second):
				}
				from := time.Now()
				own, err := w.ownRun(ctx, client)
				if err != nil {
					w.tell("no answer")
					t.Fatal(err)
				}
				asked = append(asked, from, time.Now())
				w.saw(own, quiet, asked)
				var rounds []spec.EngineRound
				for _, p := range own.Processes {
					for _, r := range p.Rounds {
						if r.Why == quiet && !ranBeside(r, asked) {
							rounds = append(rounds, r)
						}
					}
				}
				if len(rounds) < 3 {
					continue
				}
				w.tell("three quiet rounds")
				chain := ledgerOf(ctx, t, client)
				for _, r := range rounds {
					if r.Failed != "" || r.Database["SealLine"] == 0 {
						t.Errorf("a quiet round that failed or counted nothing proves nothing: %q, %v", r.Failed, r.Database)
					}
					for message, times := range r.Database {
						want := still[message]
						if message == "LedgerAfter" && pastAnothersLine(r, chain) {
							want = 1
						}
						if times > want {
							t.Errorf("with %d agents and nothing changed a round asked %s %d times, want %d", n, message, times, want)
						}
					}
				}
				return
			}
		})
	}
}
