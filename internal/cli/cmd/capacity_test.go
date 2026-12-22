package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// the view's made-up machine, every process 100 MB, and acme's roster:
// as the fixtures have it, its builders not running, or only hub and
// shop-lead, the two that run.
func capacityMachine(t *testing.T, everyRole bool) string {
	t.Helper()
	swap(t, &capacityConfig, func(paths.Dirs) (read.Config, error) {
		cfg := readtest.Config(t)
		cfg.Footprint = func(int) (int64, error) { return 100 << 20, nil }
		return cfg, nil
	})
	file := filepath.Join(t.TempDir(), "skein.toml")
	roster := `project = "acme"
skein   = "0.1"
cap     = 6
launcher = "tmux"
home    = "/acme-home"

[[agent]]
name     = "hub"
role     = "orchestrator"
repo     = "acme/hq"
worktree = "hub"

[[agent]]
name       = "shop-lead"
role       = "lead"
reports_to = "hub"
repo       = "acme/shop"
worktree   = "shop-lead"
`
	if !everyRole {
		b, err := os.ReadFile(filepath.Join(readtest.Root(), "acme", "skein.toml"))
		if err != nil {
			t.Fatal(err)
		}
		roster = string(b)
	}
	// its home as the made-up sessions have it: /acme-home is no absolute path on Windows
	if !strings.Contains(roster, `"/acme-home"`) {
		t.Fatal("the roster names no home")
	}
	roster = strings.Replace(roster, `"/acme-home"`, "'"+readtest.Home()+"'", 1)
	if err := os.WriteFile(file, []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// plan --capacity is the view's capacity plan printed for a person,
// and says the samples are thin. What it costs when this fails: a person
// writes a machine cap into machine.toml from a number that is not what
// the view shows, or reads one sample as a week's.
func TestGoldenPlanCapacity(t *testing.T) {
	file := capacityMachine(t, false)
	out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: file, Capacity: "mini"}) })
	if code != ending.Code(ending.Failed) {
		t.Errorf("a role with no sample: exit %d, want failed (R5):\n%s", code, out)
	}
	says(t, "a role with no sample", out, "unread", "thin")
	golden(t, "plan-capacity-unread.txt", out)

	out, code = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: file, Capacity: "mini", JSON: true}) })
	if code != ending.Code(ending.Failed) {
		t.Errorf("--json, a role with no sample: exit %d", code)
	}
	var c api.Capacity
	if err := json.Unmarshal([]byte(out), &c); err != nil || c.Cap != nil || c.Profile.Name != "mini" {
		t.Errorf("--json is not the view's Capacity with no cap: %v\n%s", err, out)
	}
	golden(t, "plan-capacity-unread.json", out)
}

// With every role sampled the plan names the fit, the limit that binds and
// the cap, and still calls itself thin.
//
// What it costs when this fails: the plan says a fleet fits without naming the limit that binds, or drops the thin-sample warning.
func TestPlanCapacityFitsWhenEveryRoleIsSampled(t *testing.T) {
	file := capacityMachine(t, true)
	out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: file, Capacity: "mini"}) })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	says(t, "the fit", out, "the roster 8 times", "suggested machine cap 16", "CPU binds before memory", "thin")
	golden(t, "plan-capacity-mini.txt", out)
}

// A profile machine.toml does not hold is the command line's mistake, 64,
// naming the ones it does.
//
// What it costs when this fails: a mistyped --profile plans against no profile, and the person is not told which exist.
func TestPlanCapacityRefusesAnUnknownProfile(t *testing.T) {
	file := capacityMachine(t, false)
	out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: file, Capacity: "studio"}) })
	if code != ending.Code(ending.Usage) {
		t.Errorf("exit %d, want usage:\n%s", code, out)
	}
	says(t, "an unknown profile", out, "studio", "mini")
}
