package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fake points SKEIN_CLAUDE at skein's claude stand-in, that
// prints fixtures and refuses everything but the two calls that read.
func fake(t *testing.T) string {
	t.Helper()
	p := standin.Place(t, t.TempDir(), "claude")
	t.Setenv("SKEIN_CLAUDE", p)
	t.Setenv("FAKE_CLAUDE_MODE", "")
	return p
}

// Only the calls that read are run: --version and agents --json, with
// --all and an absolute --cwd. attach, stop, rm, --bg and a prompt are
// refused before a process starts.
//
// What it costs when this fails: a typo in a caller starts, attaches to or
// stops a session, which this build promises never to do.
func TestOnlyTheCallsThatReadAreRun(t *testing.T) {
	for _, ok := range [][]string{{"--version"}, {"agents", "--json"}, {"agents", "--json", "--all"}, {"agents", "--json", "--cwd", abs("/acme/home")}, {"agents", "--json", "--all", "--cwd", abs("/x")}} {
		if !readOnly(ok) {
			t.Errorf("%v was refused", ok)
		}
	}
	for _, no := range [][]string{nil, {}, {"attach", "a1"}, {"stop", "a1"}, {"rm", "a1"}, {"--bg"}, {"agents"}, {"agents", "--json", "--cwd"}, {"agents", "--json", "--cwd", "rel"}, {"agents", "--json", "--all", "--all"}, {"-p", "hi"}, {"--version", "--bg"}, {"agents", "--json", "--add-dir", "/x"}} {
		if readOnly(no) {
			t.Errorf("%v was let through", no)
		}
		if _, err := Exec(context.Background(), Call{Args: no}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%v: %v", no, err)
		}
	}
}

// The failures a real claude can have, each injected through the fake:
// missing, slow past the time limit, printing garbage, printing too much,
// and exiting non-zero. Each is an error that says which, never an empty
// list read as "no sessions".
func TestEveryWayClaudeFailsIsSaid(t *testing.T) {
	p := fake(t)
	ctx := context.Background()
	list := Call{Args: []string{"agents", "--json"}, ConfigDir: t.TempDir()}
	if out, err := Exec(ctx, list); err != nil || strings.TrimSpace(string(out)) != "[]" {
		t.Fatalf("the fake's empty list: %q %v", out, err)
	}
	if out, err := Exec(ctx, Call{Args: []string{"--version"}}); err != nil || !strings.HasPrefix(string(out), "2.1.304") {
		t.Fatalf("%q %v", out, err)
	}

	// Named as the stand-in is, .exe and all on Windows, where go-proc refuses
	// any other name as no program before it looks for the file.
	t.Setenv("SKEIN_CLAUDE", filepath.Join(filepath.Dir(p), "no-such-"+filepath.Base(p)))
	if _, err := Exec(ctx, list); !errors.Is(err, ErrMissing) {
		t.Errorf("missing: %v", err)
	}
	t.Setenv("SKEIN_CLAUDE", "claude")
	if _, err := Exec(ctx, list); err == nil {
		t.Error("a relative SKEIN_CLAUDE was run")
	}
	fake(t)

	t.Setenv("FAKE_CLAUDE_MODE", "slow")
	if _, err := run(ctx, list, 300*time.Millisecond, MaxOutput); !errors.Is(err, ErrTimeout) {
		t.Errorf("slow: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Exec(cctx, list); err == nil {
		t.Error("a cancelled call ran")
	}

	t.Setenv("FAKE_CLAUDE_MODE", "huge")
	if _, err := Exec(ctx, list); !errors.Is(err, ErrTooLarge) {
		t.Errorf("huge: %v", err)
	}
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	if _, err := Exec(ctx, list); err == nil || strings.Contains(err.Error(), "fake failure") {
		t.Errorf("fail: %v (stderr must not be repeated)", err)
	}
	t.Setenv("FAKE_CLAUDE_MODE", "garbage")
	out, err := Exec(ctx, list)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseAgents(out); !errors.Is(err, ErrNotAList) {
		t.Errorf("garbage: %v", err)
	}
}

// A call's whole tree ends with it: a process the program left behind,
// holding its stdout, is ended as the call returns, and the call reads what
// the program printed, not an error for a pipe still held.
//
// What it costs when this fails: every read of the session list can leave a
// claude child running on the machine, one more each poll of the view.
func TestACallLeavesNoProcessBehind(t *testing.T) {
	fake(t)
	t.Setenv("FAKE_CLAUDE_MODE", "left")
	out, err := Exec(t.Context(), Call{Args: []string{"agents", "--json"}, ConfigDir: t.TempDir()})
	if err != nil || strings.TrimSpace(string(out)) != "[]" {
		t.Errorf("a call whose program left a process holding its output: %q %v", out, err)
	}
}

// A call runs in the home it is given and nowhere else: CLAUDE_CONFIG_DIR
// set to it, or taken out of the environment for the default home.
func TestACallRunsInItsOwnHome(t *testing.T) {
	fake(t)
	log := filepath.Join(isolate.TempDir(t), "log")
	t.Setenv("FAKE_CLAUDE_LOG", log)
	t.Setenv("CLAUDE_CONFIG_DIR", "/somewhere/else")
	work := isolate.TempDir(t)
	for _, c := range []Call{{Args: []string{"agents", "--json"}, ConfigDir: work}, {Args: []string{"agents", "--json"}}} {
		if _, err := Exec(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(log)
	if got := string(b); got != work+" agents --json\ndefault agents --json\n" {
		t.Errorf("%q", got)
	}
}

// Claude's config home is the variable spec names: a start's environment,
// which spec.Env writes, and a call's, which env writes, both set it under
// spec.ConfigDirVar, so a home a start runs in is the home its reads look in.
//
// What it costs when this fails: a start runs in one config home and the
// session list reads another, so the agent it started is never seen.
func TestClaudesConfigDirIsSpecs(t *testing.T) {
	if ConfigDirVar != spec.ConfigDirVar {
		t.Fatalf("claude's %q, spec's %q", ConfigDirVar, spec.ConfigDirVar)
	}
	cmd, err := (&Claude{}).Start(spec.StartSpec{Project: "acme", Agent: "hub", SessionID: "8f14e45f-ceea-467a-9575-3a1c2b6d8e90",
		Dir: t.TempDir(), ConfigDir: "/homes/work"})
	if err != nil {
		t.Fatal(err)
	}
	if got := cmd.Env[spec.ConfigDirVar]; got != "/homes/work" {
		t.Errorf("the start's env: %v", cmd.Env)
	}
	if !slices.Contains(env(environ.Env{}, "/homes/work"), spec.ConfigDirVar+"=/homes/work") {
		t.Errorf("a call's env has no %s", spec.ConfigDirVar)
	}
}
