package prune

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// stopped is a registry of one more project, shop, whose fleet runs no
// rounds: its roster at file.
type stopped struct{ file string }

func (s stopped) Projects(paths.Dirs) ([]Registered, error) {
	return []Registered{{Name: "shop", File: s.file, Read: true}}, nil
}

func (s stopped) Roster(_ paths.Dirs, project string) (string, bool, error) {
	if project == "shop" {
		return s.file, true, nil
	}
	return "", false, nil
}

// The Engine prunes every project's agents' folders, a stopped fleet's too,
// as skein prune does: scratch untouched for scratch_days goes, newer
// scratch stays. It runs when nothing has been pruned, then not again within
// the day, again within the hour while the disk is below its floor, where a
// start or a job waits, and again on its own once a day has passed.
//
// What it costs when this fails: the disk fills with old scratch (it held
// 399 GB once, #3475), and every start and heavy run waits on the floor with
// nothing freeing space, so a long run ends at a refusal.
func TestTheEnginePrunesOnItsSchedule(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	shop := filepath.Join(isolate.TempDir(t), "skein.toml")
	body, err := os.ReadFile(fixtures.Roster("tidy"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shop, []byte(strings.Replace(string(body), `"tidy"`, `"shop"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().Truncate(time.Second)
	old := func(project string) string {
		p := filepath.Join(d.State, project, "agents", "builder", "scratch", "old-"+t0.Format("150405.000000000")+".md")
		write(t, p, "x", t0.Add(-10*24*time.Hour))
		return p
	}
	recent := filepath.Join(d.State, "tidy", "agents", "builder", "scratch", "recent.md")
	write(t, recent, "x", t0.Add(-time.Hour))
	projects := map[string]string{fixtures.Roster("tidy"): "tidy", shop: "shop"}
	var s Scheduled
	s = Scheduled{Dirs: d, Roster: fixtures.Roster("tidy"), Registry: stopped{shop}, Every: 24 * time.Hour, OnFloor: time.Hour,
		Plan: func(ctx context.Context, roster string) ([]Item, error) {
			return ForRoster(ctx, Deps{Project: projects[roster], Roster: roster, Registry: stopped{shop}, Dirs: d, After: 7 * 24 * time.Hour, Git: fakeGit{},
				Named: func(a string) bool { return a == "builder" }, Now: s.Now,
				Alive: func(context.Context, string, string) (bool, string) { return false, "" }})
		}}
	run := func(name string, at time.Time, below bool, wantGone bool) {
		t.Helper()
		tidy, shopOld := old("tidy"), old("shop")
		s.Now, s.Below = at, below
		gone, failed := s.Run(context.Background())
		if len(failed) != 0 {
			t.Fatalf("%s: %v", name, failed)
		}
		for _, p := range []string{tidy, shopOld} {
			if _, err := os.Stat(p); wantGone == (err == nil) {
				t.Errorf("%s: %s there %v, want gone %v (gone: %+v)", name, p, err == nil, wantGone, gone)
			}
		}
		if _, err := os.Stat(recent); err != nil {
			t.Errorf("%s: scratch under scratch_days went", name)
		}
		if !wantGone {
			_ = os.Remove(tidy) // the next run plants its own
			_ = os.Remove(shopOld)
		}
	}
	run("never pruned", t0, false, true)
	run("below the floor, ten minutes on", t0.Add(10*time.Minute), true, false)
	run("two hours on", t0.Add(2*time.Hour), false, false)
	run("below the floor, two hours on", t0.Add(2*time.Hour), true, true)
	run("a day on, on its own", t0.Add(26*time.Hour), false, true)
}
