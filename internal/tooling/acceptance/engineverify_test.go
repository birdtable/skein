//go:build cgo

package acceptance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's chain anchored by the running Engine, and said by skein verify,
// through the built programs: the roster's [record] anchor names a folder
// that is not there yet, so the Engine's worker's first send is a gap, with
// its reason; once the folder is made, the round the roster's change starts
// anchors the chain's head there, and verify lists the gap, then the anchor with its receipt,
// under a chain that holds, and ends 0.
//
// What it costs when this fails: every part of anchoring passes its own
// test, and no fleet is ever anchored, or one is and verify never says so.
func TestVerifyListsTheGapAndTheAnchorTheRunningEngineMade(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine's socket is in it, held to a socket path's length
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	to := filepath.Join(isolate.TempDir(t), "anchors") // not made yet: the first send is a gap
	roster := filepath.Join(dir, "skein.toml")
	f, err := os.OpenFile(roster, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(f, "\n[record]\nanchor = { to = %q, every = \"1s\" }\n", to)
	if cerr := f.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	engine, client := engineUp(ctx, t, installedEngine(t, nil), dir, env)
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("up", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil { // as up --apply --watch's hand-over has it
		t.Fatalf("own tidy: %v\n%s", err, engine.Out())
	}

	// verifies is verify's first answer that says want, at the 2 minutes'
	// end at the latest.
	verifies := func(want string) clitest.Result {
		t.Helper()
		for {
			r := run("verify")
			if strings.Contains(r.Stdout, want) {
				return r
			}
			select {
			case <-ctx.Done():
				log, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "watch.log"))
				t.Fatalf("verify never said %q: exit %d:\n%s\nthe Engine said:\n%s\nthe worker's log:\n%s", want, r.Code, r.Out(), engine.Out(), log)
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	verifies(" gap at line ")
	if err := os.Mkdir(to, 0o700); err != nil {
		t.Fatal(err)
	}
	// A round now, not at the floor's next minute: the Engine's worker runs one when
	// its roster's time changes, as an edit to it would.
	if later := time.Now().Add(time.Second); os.Chtimes(roster, later, later) != nil {
		t.Fatal("the roster's time could not be set")
	}
	r := verifies(" anchored line ")
	gap, anchored := strings.Index(r.Stdout, " gap at line "), strings.Index(r.Stdout, " anchored line ")
	if r.Code != 0 || gap < 0 || gap > anchored || !strings.Contains(r.Stdout, "the chain whole") || !strings.Contains(r.Stdout, ", receipt ") {
		t.Errorf("verify: exit %d, want 0 with the whole chain, its gap, then its anchor and receipt:\n%s", r.Code, r.Out())
	}
	if sent, err := os.ReadDir(to); err != nil || len(sent) != 1 {
		t.Errorf("the anchor's folder holds %v, %v; want the one receipt sent", sent, err)
	}
	if r := engine.Stop(); r.Code != 0 {
		t.Fatalf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
}
