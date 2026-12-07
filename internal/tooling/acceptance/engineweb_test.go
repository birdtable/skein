//go:build cgo

package acceptance

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// The Engine serves Skein Web, through the built programs: a skein-engine
// started with skein beside it runs skein engine web, which answers the
// page's reads on machine.toml's view_addr, with no skein view run by anyone; at
// the Engine's stop it stops answering.
//
// What it costs when this fails: the page needs a process of its own that
// a person starts, or one runs on after the Engine that served it.
func TestTheEngineServesSkeinWebUntilItStops(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine records its socket there
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	addr := freeAddr(t)
	conf := filepath.Join(env["XDG_CONFIG_HOME"], "skein")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "machine.toml"), []byte("view_addr = \""+addr+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	engine, _ := engineUp(ctx, t, installedEngine(t, nil), dir, env)

	// answers is the status of Skein Web's projects at addr, its first
	// read, or 0 where nothing answers. A test's build carries no built
	// page, so the page itself is not asked.
	answers := func() int {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/v1/projects", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for code := answers(); code != http.StatusOK; code = answers() {
		select {
		case <-ctx.Done():
			log, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "web.log"))
			t.Fatalf("Skein Web did not answer on %s within 2 minutes (last %d): the Engine said:\n%s\nits log:\n%s", addr, code, engine.Out(), log)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if r := engine.Stop(); r.Code != 0 {
		t.Fatalf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
	if code := answers(); code != 0 {
		t.Errorf("Skein Web answers %d on %s after the Engine stopped", code, addr)
	}
}
