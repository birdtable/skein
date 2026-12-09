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
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fullAutoStore is the store part of the full-auto case: a fleet's database keeps a day's detail
// no longer than machine.toml's keep_days, so a fleet running for weeks does not fill the disk. A
// tool call from before the cut-off is gone once the Engine, restarted, sweeps, and one from
// today is kept.
func fullAutoStore(t *testing.T) {
	t.Parallel()
	env := map[string]string{}
	stop := enginetest.Start(t, isolate.TempDir(t), env)
	state, fleet := env["XDG_STATE_HOME"], isolate.TempDir(t)
	roster := filepath.Join(fleet, "skein.toml")
	writeFile(t, roster, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n")
	writeFile(t, filepath.Join(state, "skein", "projects.toml"),
		"[project.acme]\nfile = \""+roster+"\"\nregistered = 2026-10-21T08:00:00Z\n")
	client := engineclient.AtSocket(filepath.Join(state, "skein"))
	ctx := t.Context()
	if _, err := client.Own(ctx, spec.Fleet{Name: "acme", File: roster}); err != nil {
		t.Fatal(err)
	}
	put := func(at time.Time) {
		t.Helper()
		e := event.Event{TS: at, Project: "acme", Agent: "hub", Kind: spec.SpoolToolBefore, Src: "hook", V: event.Version}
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
		rows, err := client.EventsOfKind(ctx, "acme", spec.SpoolToolBefore, now.Add(-100*time.Hour), time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if got := held(); got != 2 {
		t.Fatalf("before any sweep the database holds %d tool calls, want the 2 put there", got)
	}
	// a day's keep, and the Engine again: it sweeps each fleet it owns as it starts
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	was, err := os.ReadFile(mt)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, mt, string(was)+"\n[store]\nkeep_days = 1\n")
	stop()
	enginetest.Again(t, isolate.TempDir(t), env)
	for end := time.Now().Add(time.Minute); held() != 1 && time.Now().Before(end); {
		pauseFor(t, 200*time.Millisecond)
	}
	if got := held(); got != 1 {
		t.Fatalf("after a sweep at keep_days 1 the database holds %d tool calls, want only today's", got)
	}
	// the sweep takes the rows and then says so in the ledger, so the line can land after the
	// count has fallen: wait for it as the count was waited for
	ledger := enginetest.Ledger(t, env, "acme")
	for end := time.Now().Add(time.Minute); !strings.Contains(ledger, "swept") && time.Now().Before(end); ledger = enginetest.Ledger(t, env, "acme") {
		pauseFor(t, 200*time.Millisecond)
	}
	if !strings.Contains(ledger, "swept") {
		t.Errorf("the ledger never said the database was swept, though the rows went:\n%s", ledger)
	}
}
