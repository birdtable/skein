package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// fullAutoStore is the store part of the full-auto case: a fleet's database keeps a day's detail
// no longer than machine.toml's keep_days, so a fleet running for weeks does not fill the disk. A
// tool call from before the cut-off is gone once the Engine, restarted, sweeps, and one from
// today is kept.
func fullAutoStore(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	keptByTheEngine(t, dir, env, run)
	client := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein"))
	ctx := t.Context()
	put := func(at time.Time) {
		t.Helper()
		e := event.Event{TS: at, Project: "tidy", Agent: "builder-1", Kind: spec.SpoolToolBefore, Src: "hook", V: event.Version}
		e.ID = event.NewID(at)
		if err := client.PutEvent(ctx, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	put(now.Add(-72 * time.Hour))
	put(now.Add(-time.Minute))
	held := func() int {
		t.Helper()
		rows, err := client.EventsOfKind(ctx, "tidy", spec.SpoolToolBefore, now.Add(-100*time.Hour), time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if got := held(); got != 2 {
		t.Fatalf("before any sweep the database holds %d tool calls, want the 2 put there", got)
	}
	// a day's keep, and the Engine again: it sweeps each fleet it owns as it starts
	mt := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	was, err := os.ReadFile(mt)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, mt, string(was)+"\n[store]\nkeep_days = 1\n")
	enginetest.Stop(t, env)
	engineAgain(t, dir, env)
	for end := time.Now().Add(time.Minute); held() != 1 && time.Now().Before(end); {
		pauseFor(t, 200*time.Millisecond)
	}
	if got := held(); got != 1 {
		t.Fatalf("after a sweep at keep_days 1 the database holds %d tool calls, want only today's", got)
	}
	// the sweep takes the rows and then says so in the ledger, so the line can land after the
	// count has fallen: wait for it as the count was waited for
	ledger := enginetest.Ledger(t, env, "tidy")
	for end := time.Now().Add(time.Minute); !strings.Contains(ledger, "swept") && time.Now().Before(end); ledger = enginetest.Ledger(t, env, "tidy") {
		pauseFor(t, 200*time.Millisecond)
	}
	if !strings.Contains(ledger, "swept") {
		t.Errorf("the ledger never said the database was swept, though the rows went:\n%s", ledger)
	}
}
