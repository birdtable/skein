package acceptance

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// An agent whose roster denies 1,500 commands starts on a real Engine, by
// every call a start makes: the config it started with is kept and read back
// with each entry, the fleet's next round gives the Engine the same config
// whole, and skein engine and skein agent --plain answer on that roster.
//
// What it costs when this fails: a fleet that denies much can't start its
// agents, or starts them and then can't be read.
func TestAnAgentWithALongDenyListStarts(t *testing.T) {
	t.Parallel()
	const entries = 1500
	dir, env, run := fleetMachine(t)
	setUpTidy(t, env, run)
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster) //nolint:gosec // the roster the case just made
	if err != nil {
		t.Fatal(err)
	}
	deny := make([]string, entries)
	for i := range deny {
		deny[i] = fmt.Sprintf("%q", fmt.Sprintf("Bash(acme deploy --environment production-%d *)", i))
	}
	long := strings.Replace(string(b), "\n[agents]", "\n[defaults]\ndeny = ["+strings.Join(deny, ", ")+"]\n\n[agents]", 1)
	if long == string(b) {
		t.Fatalf("the roster has no [agents] to put the deny list before:\n%s", b)
	}
	if err := os.WriteFile(roster, []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}

	if r := run("fleet", "start", "--apply"); r.Code != 0 || !startedOrRuns(r, "builder") {
		t.Fatalf("a start with %d deny entries: exit %d:\n%s", entries, r.Code, r.Out())
	}
	held := func(body []byte) int { return bytes.Count(body, []byte("Bash(acme deploy --environment production-")) }
	if c := enginetest.StartedConfig(t, env, "tidy", "builder"); held(c.Body) < entries {
		t.Errorf("the config builder started with holds %d of %d deny entries", held(c.Body), entries)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	client := engineclient.AtSocket(stateOf(env))
	for got := 0; got < entries; {
		g, err := client.LastGiven(ctx, "tidy")
		for _, c := range g.Config {
			if c.Agent == "builder" {
				got = held(c.Effective)
			}
		}
		if got >= entries {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the round's copy of builder's config holds %d of %d deny entries (%v): the Engine said:\n%s", got, entries, err, enginetest.Output(env))
		case <-time.After(100 * time.Millisecond):
		}
	}

	if r := run("engine"); r.Code != 0 || strings.Contains(r.Out(), "too large") {
		t.Errorf("skein engine: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "--plain"); r.Code != 0 || !strings.Contains(r.Out(), "builder") || strings.Contains(r.Out(), "too large") {
		t.Errorf("skein agent --plain: exit %d, want builder listed:\n%s", r.Code, r.Out())
	}
}
