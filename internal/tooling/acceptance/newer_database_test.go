//go:build cgo

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// stepsBuilt is the variable a build links to step its databases past the
// record's last version (store.stepsBuilt), as a newer skein's are.
const stepsBuilt = "github.com/birdtable/skein/internal/engine/store.stepsBuilt"

// A fleet's database a newer skein wrote, its version past this skein's
// last step, is refused as the running Engine opens it: status --json and
// the view's snapshot each say the hook events are unread and that a newer
// skein wrote the database, naming both versions, and status still lists
// the agent adopted into it, its state from Claude's own list (R5: unread,
// never empty).
//
// What it costs when this fails: a skein run after a newer one reads tables
// whose shape it does not know, and shows what it read wrong, or nothing, as
// the fleet's state.
func TestAFleetDatabaseANewerSkeinWroteReadsAsUnread(t *testing.T) {
	t.Parallel()
	dir, env, run := ungrown(t)
	stop := enginetest.Start(t, dir, env)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	ops := isolate.TempDir(t) // builder's session, adopted, so status reads its hook events
	session := fmt.Sprintf(`{"sessionId":"eeeeeeee-3333-4333-8333-333333333333","pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1}`, os.Getpid(), ops)
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json"), []byte("["+session+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("adopt", "ops", "--as", "builder", "--dir", "--apply"); r.Code != 0 {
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

	r := run("status", "--json")
	var s struct {
		Agents []struct{ Name, State string }
		Unread []string
	}
	if err := json.Unmarshal([]byte(r.Stdout), &s); err != nil {
		t.Fatalf("status --json: exit %d: %v\n%s", r.Code, err, r.Out())
	}
	said := strings.Join(s.Unread, "\n")
	if !newerSaid(said) || !strings.Contains(said, "the hook events are unread") {
		t.Errorf("status --json's unread: %q, want the hook events unread, naming a newer skein's database at version 2 and this one's last step, 1", s.Unread)
	}
	if len(s.Agents) != 1 || s.Agents[0].Name != "builder" || s.Agents[0].State != "idle" {
		t.Errorf("status --json's agents: %+v, want builder, idle from the list", s.Agents)
	}
	if why := snapshotHooksUnread(t, dir, env); !newerSaid(why) {
		t.Errorf("the view's snapshot: the hook events unread because %q, want a newer skein's database at version 2 and this one's last step, 1", why)
	}
}

// newerSaid is whether said names the refusal of a newer skein's database
// at version 2 by this skein, whose last step is 1.
func newerSaid(said string) bool {
	return strings.Contains(said, "a newer skein wrote it") && strings.Contains(said, "version 2") && strings.Contains(said, "last step is 1")
}

// newerFleetDatabase is where tidy's database lies once an Engine built as a
// newer skein, on a state folder of its own, owned tidy and stopped.
func newerFleetDatabase(t *testing.T, dir string, env map[string]string) string {
	t.Helper()
	at := maps.Clone(env)
	at["XDG_STATE_HOME"], at["XDG_CONFIG_HOME"] = testkit.ShortDir(t), testkit.ShortDir(t)
	release := isolate.TempDir(t) // the newer Engine, with its worker beside it
	engine := enginetest.Program.X(stepsBuilt, "2").Install(t, release, "skein-engine")
	skeinProgram.Install(t, release, "skein")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	p, client := engineUp(ctx, t, engine, dir, at)
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: filepath.Join(dir, "skein.toml")}); err != nil {
		t.Fatalf("the newer Engine's own of tidy: %v\n%s", err, p.Out())
	}
	if r := p.Stop(); r.Code != 0 {
		t.Fatalf("the newer Engine's stop: code %d:\n%s", r.Code, r.Out())
	}
	db, err := paths.Dirs{State: stateOf(at)}.FleetDatabase("tidy")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// snapshotHooksUnread is why the view's snapshot of tidy says the hook
// events are unread, "" where it does not, from Skein Web started in dir and
// stopped.
func snapshotHooksUnread(t *testing.T, dir string, env map[string]string) string {
	t.Helper()
	addr := freeAddr(t)
	p := clitest.Start(t, dir, env, "engine", "web", "--addr", addr)
	defer p.Stop()
	for range 200 {
		resp, err := http.Get("http://" + addr + "/api/v1/p/tidy/snapshot") //nolint:noctx // the binary under test, on loopback
		if err == nil {
			raw, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			var snap struct {
				Unread []struct{ What, Why string } `json:"unread"`
			}
			if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &snap) != nil {
				t.Fatalf("the view's snapshot: %d:\n%s", resp.StatusCode, raw)
			}
			for _, u := range snap.Unread {
				if u.What == "the hook events" {
					return u.Why
				}
			}
			return ""
		}
		<-time.After(50 * time.Millisecond)
	}
	t.Fatalf("the view never answered:\n%s", p.Out())
	return ""
}
