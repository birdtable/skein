package main

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A loop inside the Engine reads an agent as its process ends, by the
// system's notice, whatever else its rounds do: here another agent's start
// fails beside it. No hook tells of a kill, and the safety round is far off.
//
// What it costs when this fails: an agent that crashed or was killed stays
// down, and holds its place under the cap, until the safety round.
func TestALoopInTheEngineReadsAKilledAgentAtOnce(t *testing.T) {
	t.Parallel()
	b, home := builtForRounds(t)
	file := filepath.Join(home, "skein.toml")
	roster := strings.Replace(noAgents(home), "cap = 1", "cap = 3", 1) +
		"hub = { kind = \"lead\", repo = \"me/acme\" }\nbuilder = { kind = \"builder\", reports_to = \"hub\", repo = \"me/acme\" }\n\n[sweep]\nevery = \"1h\"\n"
	if err := os.WriteFile(file, []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	session := exec.CommandContext(t.Context(), "sleep", "300")
	if err := session.Start(); err != nil {
		t.Fatalf("start sleep, builder's process: %v", err)
	}
	t.Cleanup(func() { _ = session.Process.Kill(); _ = session.Wait() })
	pid := session.Process.Pid
	start, err := proc.Start(pid)
	if err != nil {
		t.Fatal(err)
	}
	// builder's session as the fake tmux keeps one, its pane's process this one
	pane := filepath.Join(home, "faketmux", "sessions", "acme_builder")
	if err := os.MkdirAll(pane, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"env": "", "dir": home + "\n", "argv": "claude\n", "pid": strconv.Itoa(pid) + "\n", "opt@skein-project": "acme", "opt@skein-agent": "builder"} {
		if err := os.WriteFile(filepath.Join(pane, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute) // the Engine's own life; each round has its own
	defer cancel()
	p, err := b.Env("SKEIN_GH=/nonexistent/gh", "SKEIN_CSWAP_DIR="+filepath.Join(home, "no-switcher")).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	state := stateIn(t, home)
	client := engineclient.AtSocket(state)
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	if err := client.PutBinding(ctx, spec.Binding{Schema: 2, Project: "acme", Agent: "builder", SessionID: "11111111-1111-4111-8111-111111111111",
		PID: &pid, PIDStart: start, Source: "startup", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// whys is what woke each round, once one of them holds what. Each wait has a
	// minute of its own: a loop waits up to half a minute after a round
	// (spec.GapAfter), and a slow runner's rounds took 20 s apart before the kill
	whys := func(what string) {
		t.Helper()
		var got []string
		wait, done := context.WithTimeout(ctx, time.Minute)
		defer done()
		for began := time.Now(); ; {
			if own, err := client.OwnRun(ctx); err == nil {
				got = nil
				for _, q := range own.Processes {
					for _, r := range q.Rounds {
						got = append(got, r.Why)
					}
				}
			}
			if strings.Contains(strings.Join(got, "\n"), what) {
				return
			}
			select {
			case <-wait.Done():
				log, _ := os.ReadFile(filepath.Join(state, "acme", watchLog)) // none where no round was made
				var lines strings.Builder
				_ = client.Ledger(context.WithoutCancel(ctx), "acme", event.LocalMachine(), &lines) // for the message alone
				t.Fatalf("no round for %q in %s, only for %q; hub: %s; acme's log:\n%s\nits ledger:\n%s", what, time.Since(began).Round(time.Second), got, queuedWhy(lines.String(), "hub"), log, lines.String())
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	// hub's own round first: a round is named for the first event it runs
	// for, and an end within the gap after the round before joins that one
	whys("changed: hub")
	if err := session.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	whys("the process of builder ended")
}
