package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fakeLaunchctl has the runner call the stand-in, in a HOME of the test's own,
// and is the stand-in's folder.
func fakeLaunchctl(t *testing.T) string {
	t.Helper()
	fake := standin.Place(t, isolate.TempDir(t), launchctl)
	isolate.Home(t, isolate.TempDir(t))
	dir := isolate.TempDir(t)
	t.Setenv("SKEIN_LAUNCHCTL", fake)
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_DIR", dir)
	return dir
}

// acmeUnit is a unit h takes, which runs skein for acme.
func acmeUnit(t *testing.T, h Host) spec.ServiceUnit {
	t.Helper()
	return spec.ServiceUnit{Label: h.Label("acme"), Skein: "/box/bin/skein", Dir: "/w", Args: []string{},
		Log: filepath.Join(isolate.TempDir(t), "skein", "acme", "watch.log")}
}

// launchd's bootstrap exits 5 (Input/output error) while the label it
// replaces is still going away, and 37 while that is under way: the same
// call a moment later takes. Install, Restart and Start try again with a
// backoff, and a bootstrap that takes on a later try is a success.
//
// What it costs when this fails: one reload that met the race leaves the
// Engine unloaded, and every hook refuses every tool call until a person
// runs skein engine start.
func TestABootstrapThatExits5IsTriedAgainAndTakes(t *testing.T) {
	drives(t, spec.ManagerLaunchd)
	ctx := context.Background()
	dir := fakeLaunchctl(t)
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_BUSY", "1")
	var waits []time.Duration
	h := New()
	h.Pause = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	u := acmeUnit(t, h)
	if err := h.Install(ctx, u); err != nil {
		t.Fatalf("the install after one exit 5: %v", err)
	}
	if len(waits) != 1 || waits[0] <= 0 {
		t.Errorf("waits between the tries: %v, want one", waits)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	if n := strings.Count(string(calls), "bootstrap "); n != 2 {
		t.Errorf("bootstrap was run %d times, want 2:\n%s", n, calls)
	}
	if j, err := h.State(ctx, u.Label); err != nil || j.Phase != spec.PhaseRunning {
		t.Errorf("after the install: %+v %v", j, err)
	}
}

// A bootstrap that exits 5 on every try ends the install with an error that
// says what launchd still holds, not only the exit code, after a bounded
// number of tries.
//
// What it costs when this fails: a person reads "exit 5" and has no word
// of whether the old Engine is loaded, gone or half there.
func TestABootstrapThatKeepsExiting5SaysWhatIsStillLoaded(t *testing.T) {
	drives(t, spec.ManagerLaunchd)
	ctx := context.Background()
	fakeLaunchctl(t)
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_BUSY", "1000")
	waits := 0
	h := New()
	h.Pause = func(context.Context, time.Duration) error { waits++; return nil }
	u := acmeUnit(t, h)
	err := h.Install(ctx, u)
	if err == nil {
		t.Fatal("an install whose bootstrap never took succeeded")
	}
	if waits == 0 || waits > 10 {
		t.Errorf("waits: %d, want a few", waits)
	}
	if !strings.Contains(err.Error(), gp.ManagerLaunchd.String()+" holds no "+u.Label) {
		t.Errorf("the error does not say what is loaded: %v", err)
	}
}
