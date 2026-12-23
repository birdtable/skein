package forgecalls_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/forge/github/shim"
	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// TestAnAgentPastItsShareKeepsItsSignIn: through the shim's own reading of
// gh's arguments, with the share used up, the token read and the git
// credential helper are answered by the real gh, and gh api does not reach
// it and is told when the next call goes through.
//
// What it costs when this fails: an agent past its share loses its sign-in,
// gh and git both, or is refused with no time to wait for.
func TestAnAgentPastItsShareKeepsItsSignIn(t *testing.T) { //nolint:paralleltest // serial: sets SKEIN_GH and takes the process's stdout
	dir := isolate.TempDir(t)
	routes, calls := filepath.Join(dir, "routes.json"), filepath.Join(dir, "calls")
	if err := os.WriteFile(routes, []byte(`{"auth token":{"out":"made-up-token"},"auth git-credential get":{"out":"password=made-up-token"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_GH", standin.Place(t, dir, "gh"))
	t.Setenv("SKEIN_FAKE_GH_ROUTES", routes)
	t.Setenv("SKEIN_FAKE_GH_CALLS", calls)

	now := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	spent := now.Add(-10 * time.Minute)
	var warn bytes.Buffer
	d := forgecalls.Deps{CLI: shim.CLI{}, Warn: &warn, Now: func() time.Time { return now },
		Calls:  events{read: spec.SpoolRead{Events: []spec.SpoolEvent{call("builder-2", spec.ForgeREST, spent, false)}}},
		Rule:   &forgecalls.Rule{Share: 1},
		Append: func(context.Context, paths.Dirs, spec.SpoolEvent) error { return nil }}
	who := forgecalls.Caller{Project: "acme", Agent: "builder-2"}
	run := func(args ...string) (int, string) {
		t.Helper()
		out, err := os.Create(filepath.Join(dir, "out"))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close() //nolint:errcheck // read back below, before this
		was := os.Stdout
		os.Stdout = out //nolint:reassign // the real gh writes to the process's own stdout
		code, err := forgecalls.Run(context.Background(), d, who, args)
		os.Stdout = was //nolint:reassign // put back
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		b, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		return code, strings.TrimSpace(string(b))
	}

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"auth", "token"}, "made-up-token"},
		{[]string{"auth", "git-credential", "get"}, "password=made-up-token"},
	} {
		if code, out := run(c.args...); code != 0 || out != c.want {
			t.Errorf("%q = %d, %q, want the real gh's %q", c.args, code, out, c.want)
		}
	}
	if warn.Len() != 0 {
		t.Errorf("a sign-in read said %q, want nothing", warn.String())
	}

	code, out := run("api", "repos/acme/app/issues/1")
	next := spent.Add(forgecalls.Window + time.Minute).Local().Format("15:04")
	if code != 1 || out != "" || !strings.Contains(warn.String(), "goes through at "+next) {
		t.Errorf("gh api = %d, %q, stderr %q, want it refused until %s", code, out, warn.String(), next)
	}
	asked, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if want := "auth token\nauth git-credential get\n"; strings.ReplaceAll(string(asked), "\r\n", "\n") != want {
		t.Errorf("the real gh was asked %q, want %q", asked, want)
	}
}
