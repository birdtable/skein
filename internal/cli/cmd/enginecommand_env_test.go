package cmd

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A Command that carries its caller's environment reads skein's folders, the
// runtime's home and the account switcher's folder in it, one caller after
// another, and one that carries none reads its worker's.
//
// What it costs when this fails: a start handed on by one person places the
// agent in another's config home, on another's account.
func TestACommandReadsItsFoldersInItsCallersEnvironment(t *testing.T) {
	own, one, two := isolate.TempDir(t), isolate.TempDir(t), isolate.TempDir(t)
	homeVar := spec.Wired.Runtime("").Env.EnvSettings()[1]
	t.Setenv(homeVar, own)
	t.Setenv("SKEIN_CSWAP_DIR", own)
	d := envDirs(t)
	swap(t, &ReadDirsIn, func(getenv func(string) string) (paths.Dirs, error) {
		in := d
		in.Data = getenv("SKEIN_CSWAP_DIR")
		return in, nil
	})
	var read []string
	swapRun(t, names.Start, func(ctx context.Context, _ string, _ map[string]string) int {
		folders, code := readFolders(ctx)
		switcher, err := switcherIn(ctx)
		if err != nil {
			t.Error(err)
		}
		read = append(read, folders.Data, runtimeHome(ctx, folders.Home), switcher)
		return code
	})
	do := commandDo(&crew{Dirs: d}, "")
	for _, home := range []string{one, two, own} {
		c := spec.EngineCommand{Command: names.Start, Args: map[string]string{argConfig: d.Config, argRuntimeHome: home}}
		if home != own {
			c.Env = map[string]string{homeVar: home, "SKEIN_CSWAP_DIR": home}
		}
		if a := do(t.Context(), c); a.Declined != "" || a.Code != 0 {
			t.Fatalf("the Command of %s: %+v", home, a)
		}
	}
	if want := []string{one, one, one, two, two, two, d.Data, own, own}; !slices.Equal(read, want) {
		t.Errorf("the Commands read\n%q, want each its caller's\n%q", read, want)
	}
	defer environ.MustBeCarried()()
	if _, _, _, err := machineHomesIn(t.Context(), d); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("the config homes of no fleet, in a process of several: %v", err)
	}
}
