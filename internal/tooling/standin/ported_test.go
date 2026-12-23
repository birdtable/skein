package standin_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	testkit "github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The hatch stand-in ends armed and arm by their variables, gives a reason
// only on armed's 1 and arm's 2, refuses a git variable even when empty, and
// logs each call under the folder it ran in.
//
// What it costs when this fails: a clone reads armed, or refused, on one
// system and not another, and the tests of skein's arming pass on neither's
// truth.
func TestTheHatchStandInEndsEachCallByItsVariables(t *testing.T) {
	t.Parallel()
	argv := programs(t, "hatch")["go"]
	log := filepath.Join(isolate.TempDir(t), "log")
	cases := []struct {
		env  string
		args []string
		code int
		err  string
	}{
		{"", []string{"hook", "armed", "--hooks", ".githooks"}, 0, ""},
		{"", []string{"hook", "arm"}, 0, ""},
		{"SKEIN_FAKE_HATCH_ARMED=1", []string{"hook", "armed"}, 1, "hatch hook armed: not armed: core.hooksPath is not set\n"},
		{"SKEIN_FAKE_HATCH_ARMED=2", []string{"hook", "armed"}, 2, ""},
		{"SKEIN_FAKE_HATCH_ARM=2", []string{"hook", "arm"}, 2, "hatch hook arm: refused: the ref commits post-checkout\n"},
		{"SKEIN_FAKE_HATCH_ARM=1", []string{"hook", "arm"}, 1, ""},
		{"SKEIN_FAKE_HATCH_ARMED=", []string{"hook", "armed"}, 0, ""},
		{"", []string{"hook"}, 2, "fake hatch: hook\n"},
		{"", []string{"secrets", "x"}, 2, "fake hatch: secrets x\n"},
		{"GIT_DIR=/x", []string{"hook", "armed"}, 2, "hatch hook armed: refused: GIT_DIR is set\n"},
		{"GIT_WORK_TREE=", []string{"hook", "arm"}, 2, "hatch hook arm: refused: GIT_WORK_TREE is set\n"},
		{"GIT_TERMINAL_PROMPT=0", []string{"hook", "armed"}, 0, ""},
	}
	for _, c := range cases {
		r := noGit(t, argv, []string{"SKEIN_FAKE_HATCH_LOG=" + log, c.env}, c.args...)
		if r.code != c.code || r.err != c.err || r.out != "" {
			t.Errorf("%s hatch %v: exit %d, stderr %q, stdout %q; want %d and %q", c.env, c.args, r.code, r.err, r.out, c.code, c.err)
		}
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != len(cases) || !strings.HasSuffix(lines[0], "|hook armed --hooks .githooks") || !filepath.IsAbs(strings.SplitN(lines[0], "|", 2)[0]) {
		t.Errorf("the log holds %d lines for %d calls, the first %q", len(lines), len(cases), lines[0])
	}
}

// The systemctl stand-in loads a unit while its file is in the user's systemd
// folder: enable --now gives it pid 4242, each start one more, stop none,
// enable alone starts nothing, and a reload forgets a unit whose file is gone.
//
// What it costs when this fails: skein's reading of a systemd user unit is
// tested against answers no systemctl gives.
func TestTheSystemctlStandInHoldsAUnitWhileItsFileIsThere(t *testing.T) {
	t.Parallel()
	argv := programs(t, "systemctl")["go"]
	d, cfg := isolate.TempDir(t), isolate.TempDir(t)
	file := filepath.Join(cfg, "systemd", "user", "u.service")
	env := []string{"SKEIN_FAKE_SYSTEMCTL_DIR=" + d, "XDG_CONFIG_HOME=" + cfg}
	all := "LoadState,UnitFileState,ActiveState,SubState,Result,MainPID,FragmentPath"
	steps := []struct {
		does func()
		args []string
		code int
		out  string
		err  string
	}{
		{nil, []string{"status"}, 64, "", "fake systemctl: --user only: status\n"},
		{nil, []string{"--user", "bogus"}, 64, "", "fake systemctl: no such call: bogus\n"},
		{nil, []string{"--user", "show", "-p", "Version"}, 0, "Version=257\n", ""},
		{nil, []string{"--user", "enable", "u.service"}, 1, "", "Failed to enable unit: Unit file u.service does not exist.\n"},
		{nil, []string{"--user", "enable", "--now", "u.service"}, 1, "", "Failed to enable unit: Unit file u.service does not exist.\n"},
		{nil, []string{"--user", "show", "-p", all, "u.service"}, 0, "LoadState=not-found\nUnitFileState=\nActiveState=inactive\nSubState=dead\nResult=success\nMainPID=0\nFragmentPath=\n", ""},
		{nil, []string{"--user", "start", "u.service"}, 5, "", "Failed to start u.service: Unit u.service not found.\n"},
		{nil, []string{"--user", "stop", "u.service"}, 1, "", ""},
		{func() { write(t, file, "x") }, []string{"--user", "enable", "--now", "u.service"}, 0, "", ""},
		{nil, []string{"--user", "show", "-p", all, "u.service"}, 0, "LoadState=loaded\nUnitFileState=enabled\nActiveState=active\nSubState=running\nResult=success\nMainPID=4242\nFragmentPath=" + file + "\n", ""},
		{nil, []string{"--user", "restart", "u.service"}, 0, "", ""},
		{nil, []string{"--user", "show", "-p", "MainPID,Nope,SubState", "u.service"}, 0, "MainPID=4243\nSubState=running\n", ""},
		{nil, []string{"--user", "stop", "u.service"}, 0, "", ""},
		{nil, []string{"--user", "disable", "u.service"}, 0, "", ""},
		{nil, []string{"--user", "show", "-p", "UnitFileState,ActiveState,MainPID", "u.service"}, 0, "UnitFileState=disabled\nActiveState=inactive\nMainPID=0\n", ""},
		{nil, []string{"--user", "enable", "u.service"}, 0, "", ""},
		{nil, []string{"--user", "show", "-p", "UnitFileState,ActiveState,MainPID", "u.service"}, 0, "UnitFileState=enabled\nActiveState=inactive\nMainPID=0\n", ""},
		{func() { _ = os.Remove(file) }, []string{"--user", "daemon-reload"}, 0, "", ""},
		{nil, []string{"--user", "show", "-p", "LoadState,UnitFileState", "u.service"}, 0, "LoadState=not-found\nUnitFileState=\n", ""},
	}
	for i, s := range steps {
		if s.does != nil {
			s.does()
		}
		r := run(t, argv, env, s.args...)
		if r.code != s.code || r.out != s.out || r.err != s.err {
			t.Errorf("step %d, systemctl %v: exit %d, stdout %q, stderr %q; want %d, %q, %q", i, s.args, r.code, r.out, r.err, s.code, s.out, s.err)
		}
	}
	if _, err := os.Stat(filepath.Join(d, "units", "u.service")); err == nil {
		t.Error("a reload kept a unit whose file is gone")
	}
	if b, _ := os.ReadFile(filepath.Join(d, "calls.log")); strings.Count(string(b), "\n") != len(steps) { // an unread log is no lines
		t.Errorf("calls.log holds %d lines for %d calls", strings.Count(string(b), "\n"), len(steps))
	}
}

// noGit is run with no GIT_ variable but env's, as skein runs hatch: the
// tests' own environment names git's global file.
func noGit(t *testing.T, argv []string, env []string, args ...string) result {
	t.Helper()
	c := exec.CommandContext(t.Context(), argv[0], append(argv[1:], args...)...) //nolint:gosec // G204: the stand-in the test placed
	for _, kv := range append(testkit.Clean(os.Environ()), env...) {
		if kv != "" && (!strings.HasPrefix(kv, "GIT_") || slices.Contains(env, kv)) {
			c.Env = append(c.Env, kv)
		}
	}
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	code := 0
	if x, ok := errors.AsType[*exec.ExitError](err); ok {
		code = x.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{out.String(), errb.String(), code}
}

// write puts text in the file at path, its folder made.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The codex stand-in prints the recorded run where a test names none, as the
// shell fake did, and that run is the codex runtime's own recording.
//
// What it costs when this fails: a test that names no stream reads an empty
// run that ended well, and passes on what codex never printed.
func TestTheCodexStandInPrintsTheRecordedRunWhereNoneIsNamed(t *testing.T) {
	t.Parallel()
	want, err := os.ReadFile(filepath.Join("..", "..", "adapters", "runtime", "codex", "testdata", "stream.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		t.Fatal("the recorded run is empty, so this test holds nothing")
	}
	argv := programs(t, "codex")["go"]
	if got := run(t, argv, []string{"FAKE_CODEX_STREAM="}, "exec", "--json", "say hello"); got.code != 0 || got.out != string(want) {
		t.Errorf("exec with no stream named: exit %d, %q; want 0 and %q", got.code, got.out, want)
	}
}
