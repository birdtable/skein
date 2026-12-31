//go:build cgo

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// stepsBuilt is the variable a build links to step its databases past the
// record's last version (store.stepsBuilt), as a newer skein's are.
const stepsBuilt = "github.com/birdtable/skein/internal/database/store.stepsBuilt"

// newerVersion is the version a newer skein's databases are at here: far past
// the record's last, so a step the record gains never catches up with it.
const newerVersion = "99"

// A fleet's database a newer skein wrote, its version past this skein's
// last step, is refused as the running Engine opens it: status --json
// says the hook events are unread and that a newer
// skein wrote the database, naming both versions, and status still lists
// the agent adopted into it, its state from Claude's own list (R5: unread,
// never empty).
//
// What it costs when this fails: a skein agent run after a newer one reads tables
// whose shape it does not know, and shows what it read wrong, or nothing, as
// the fleet's state.
func TestAFleetDatabaseANewerSkeinWroteReadsAsUnread(t *testing.T) {
	t.Parallel()
	dir, env, run := ungrown(t)
	stop := enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	ops := isolate.TempDir(t) // builder-1's session, adopted, so status reads its hook events
	session := fmt.Sprintf(`{"sessionId":"eeeeeeee-3333-4333-8333-333333333333","pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1}`, os.Getpid(), ops)
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json"), []byte("["+session+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "import", "ops", "--as", "builder-1", "--dir"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	newer := newerFleetDatabase(t, dir, env)
	stop() // it may hold tidy's database open
	mine, err := paths.Dirs{State: stateOf(env)}.FleetDatabase("tidy")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(newer)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := os.MkdirAll(filepath.Dir(mine), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := write.FileFrom(mine, f, write.Mode(0o600)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(mine + ".wal"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	enginetest.Again(t, dir, env)

	r := run("fleet", "show", "--json")
	var s struct {
		Agents []struct{ Name, State string }
		Unread []string
	}
	if err := json.Unmarshal([]byte(r.Stdout), &s); err != nil {
		t.Fatalf("status --json: exit %d: %v\n%s", r.Code, err, r.Out())
	}
	said := strings.Join(s.Unread, "\n")
	if !newerSaid(said) || !strings.Contains(said, "the hook events are unread") {
		t.Errorf("status --json's unread: %q, want the hook events unread, naming a newer skein's database at version %s and this one's last step", s.Unread, newerVersion)
	}
	if len(s.Agents) != 1 || s.Agents[0].Name != "builder-1" || s.Agents[0].State != "idle" {
		t.Errorf("status --json's agents: %+v, want builder-1, idle from the list", s.Agents)
	}
}

// newerSaid is whether said names the refusal of a newer skein's database
// at newerVersion by this skein, and this one's last step, whose number the
// store's own test holds.
func newerSaid(said string) bool {
	return strings.Contains(said, "a newer skein wrote it") && strings.Contains(said, "version "+newerVersion) && strings.Contains(said, "last step is ")
}

// newerFleetDatabase is where tidy's database lies once an Engine built as a
// newer skein, on a state folder of its own, kept an event of tidy's and
// stopped.
func newerFleetDatabase(t *testing.T, dir string, env map[string]string) string {
	t.Helper()
	at := maps.Clone(env)
	at[clitest.VarState], at[clitest.VarConfig] = testkit.ShortDir(t), testkit.ShortDir(t)
	release := isolate.TempDir(t) // the newer Engine, with its worker beside it
	engine := enginetest.Program.X(stepsBuilt, newerVersion).Install(t, release, "skein-engine")
	enginetest.Database.X(stepsBuilt, newerVersion).Install(t, release, spec.DatabaseProgram)
	skeinProgram.Install(t, release, "skein")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	p, client := engineUp(ctx, t, engine, dir, at)
	e := event.Event{TS: time.Now(), Project: "tidy", Agent: "builder-1", Kind: spec.SpoolToolBefore, Src: "hook", V: event.Version}
	e.ID = event.NewID(e.TS)
	if err := client.PutEvent(ctx, e, nil); err != nil { // the fleet's first event, which its database is made for
		t.Fatalf("the newer Engine's first event of tidy: %v\n%s", err, p.Out())
	}
	if r := p.Stop(); r.Code != 0 {
		t.Fatalf("the newer Engine's stop: code %d:\n%s", r.Code, r.Out())
	}
	enginetest.EndDatabase(t, stateOf(at)) // it outlives its Engine, and closes the file whole as it ends
	db, err := paths.Dirs{State: stateOf(at)}.FleetDatabase("tidy")
	if err != nil {
		t.Fatal(err)
	}
	return db
}
