package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// On a home Claude is not signed in to, doctor prints one
// finding and ends not ready, and up ends with the same code for it.
//
// What it costs when this fails: a script reads doctor as ready and up as
// not, over one missing sign-in.
func TestDoctorExitOnAHomeWithNoSignInIsUps(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	for _, home := range []string{env["CLAUDE_CONFIG_DIR"], env["HOME"]} {
		if home == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := ending.Code(ending.NotReady)
	doctor := run("doctor")
	if n := strings.Count(doctor.Out(), "names no signed-in account"); doctor.Code != want || n != 1 {
		t.Errorf("doctor: exit %d, want %d, with %d findings, want 1:\n%s", doctor.Code, want, n, doctor.Out())
	}
	if up := run("fleet", "start", "--apply"); up.Code != doctor.Code || !strings.Contains(up.Out(), "names no signed-in account") {
		t.Errorf("up: exit %d, doctor's %d:\n%s", up.Code, doctor.Code, up.Out())
	}
}
