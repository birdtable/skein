package standin_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	testkit "github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// TestMain runs the tests under testkit's Main, which keeps the run's
// environment out of them and which fake's build of the stand-in needs.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// programs is the command line of the stand-in for name.
func programs(t *testing.T, name string) map[string][]string {
	t.Helper()
	return map[string][]string{"go": {standin.Place(t, t.TempDir(), name)}}
}

// result is one run of a stand-in.
type result struct {
	out, err string
	code     int
}

func run(t *testing.T, argv []string, env []string, args ...string) result {
	t.Helper()
	c := exec.CommandContext(t.Context(), argv[0], append(argv[1:], args...)...) //nolint:gosec // G204: the stand-in the test placed
	c.Env = append(testkit.Clean(os.Environ()), env...)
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

// The claude stand-in answers the two reads skein makes, from the config
// home it is given, and refuses every other call; its modes give the
// failures skein's reader must survive.
//
// What it costs when this fails: a test reads Claude's list from a stand-in
// that no longer answers as the script did, and passes on an answer the real
// claude never gives.
func TestTheClaudeStandInAnswersAsTheScriptDid(t *testing.T) {
	t.Parallel()
	for impl, argv := range programs(t, "claude") {
		home := t.TempDir()
		log := filepath.Join(t.TempDir(), "calls.log")
		env := []string{"CLAUDE_CONFIG_DIR=" + home, "FAKE_CLAUDE_MODE=", "FAKE_CLAUDE_LOG=" + log}
		for _, c := range []struct {
			env  []string
			args []string
			want result
		}{
			{nil, []string{"--version"}, result{"2.1.304 (Claude Code)\n", "", 0}},
			{[]string{"FAKE_CLAUDE_VERSION=2.2.0"}, []string{"--version"}, result{"2.2.0 (Claude Code)\n", "", 0}},
			{nil, []string{"agents", "--json"}, result{"[]\n", "", 0}},
			{nil, []string{"agents", "--json", "--all", "--cwd", "/x"}, result{"[]\n", "", 0}},
			{nil, []string{"start", "hub"}, result{"", "the fake claude refuses: start hub\n", 64}},
			{[]string{"FAKE_CLAUDE_MODE=garbage"}, []string{"agents", "--json"}, result{"{\"sessionId\": \"not an array\n", "", 0}},
			{[]string{"FAKE_CLAUDE_MODE=fail"}, []string{"agents", "--json"}, result{"", "fake failure\n", 1}},
		} {
			if got := run(t, argv, append(env, c.env...), c.args...); got != c.want {
				t.Errorf("%s: claude %v: %+v, want %+v", impl, c.args, got, c.want)
			}
		}
		agents := `[{"pid":101}]` + "\n"
		if err := os.WriteFile(filepath.Join(home, "fake-agents.json"), []byte(agents), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := run(t, argv, env, "agents", "--json", "--cwd", "/x"); got.out != agents || got.code != 0 {
			t.Errorf("%s: the fixture: %+v", impl, got)
		}
		if err := os.WriteFile(filepath.Join(home, "fake-mode"), []byte("fail\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := run(t, argv, append(env, "FAKE_CLAUDE_MODE=garbage"), "agents", "--json"); got.code != 1 {
			t.Errorf("%s: the home's fake-mode is not the mode: %+v", impl, got)
		}
		if got := run(t, argv, append(env, "FAKE_CLAUDE_MODE=huge"), "--version"); got.code != 0 {
			t.Errorf("%s: --version is answered in any mode: %+v", impl, got)
		}
		if err := os.Remove(filepath.Join(home, "fake-mode")); err != nil {
			t.Fatal(err)
		}
		if got := run(t, argv, append(env, "FAKE_CLAUDE_MODE=huge"), "agents", "--json"); len(got.out) != 9000000 || strings.Trim(got.out, " ") != "" {
			t.Errorf("%s: huge printed %d bytes", impl, len(got.out))
		}
		// the sleep itself is time.Sleep's, never measured here: slow prints nothing, late the fixture
		if got := run(t, argv, append(env, "FAKE_CLAUDE_MODE=slow", "FAKE_CLAUDE_SLEEP=1"), "agents", "--json"); got != (result{}) {
			t.Errorf("%s: slow: %+v", impl, got)
		}
		if got := run(t, argv, append(env, "FAKE_CLAUDE_MODE=late", "FAKE_CLAUDE_SLEEP=1"), "agents", "--json"); got.out != agents || got.code != 0 {
			t.Errorf("%s: late, the fixture after the sleep: %+v", impl, got)
		}
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n"); len(lines) != 13 || lines[0] != home+" --version" {
			t.Errorf("%s: the log: %q", impl, lines)
		}
		if got := run(t, argv, []string{"CLAUDE_CONFIG_DIR=", "HOME=" + t.TempDir(), "FAKE_CLAUDE_LOG=" + log}, "agents", "--json"); got.out != "[]\n" {
			t.Errorf("%s: with no config home: %+v", impl, got)
		}
		if b, _ := os.ReadFile(log); !strings.HasSuffix(string(b), "default agents --json\n") {
			t.Errorf("%s: a call with no config home is logged as %q", impl, b)
		}
	}
}

// claude's "left" mode prints its list and ends, leaving a process behind
// that holds its stdout: a reader that waits for the stream's end, and not
// for claude's, hangs.
//
// What it costs when this fails: the test of skein's reader against a held
// stream passes because nothing held it.
func TestTheClaudeStandInLeavesAProcessHoldingStdout(t *testing.T) {
	t.Parallel()
	for impl, argv := range programs(t, "claude") {
		t.Cleanup(func() { standin.EndLeft(t, argv[0]) })
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		c := exec.CommandContext(t.Context(), argv[0], append(argv[1:], "agents", "--json")...) //nolint:gosec // G204: the stand-in the test placed
		c.Env = append(testkit.Clean(os.Environ()), "CLAUDE_CONFIG_DIR="+t.TempDir(), "FAKE_CLAUDE_MODE=left")
		c.Stdout = w
		if err := c.Run(); err != nil {
			t.Fatalf("%s: %v", impl, err)
		}
		_ = w.Close()
		buf := make([]byte, 16)
		n, _ := r.Read(buf)
		if string(buf[:n]) != "[]\n" {
			t.Errorf("%s: left printed %q", impl, buf[:n])
		}
		ended := make(chan error, 1)
		go func() {
			_, err := r.Read(make([]byte, 1))
			ended <- err
		}()
		select {
		case err := <-ended:
			t.Errorf("%s: after claude ended, its stdout read %v, not held open", impl, err)
		case <-time.After(300 * time.Millisecond):
		}
		_ = r.Close()
	}
}

const plist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>dev.skein.acme</string>
</dict>
</plist>
`

// The launchctl stand-in loads, prints, kickstarts and unloads a job as
// launchd answers skein's calls, with launchd's exit codes, and keeps each
// call in calls.log.
//
// What it costs when this fails: the launchd watch's tests pass against
// answers launchd never gives, or miss the codesigning spawn one answer once was.
func TestTheLaunchctlStandInAnswersAsTheScriptDid(t *testing.T) {
	t.Parallel()
	for impl, argv := range programs(t, "launchctl") {
		d := t.TempDir()
		p := filepath.Join(t.TempDir(), "dev.skein.acme.plist")
		if err := os.WriteFile(p, []byte(plist), 0o600); err != nil {
			t.Fatal(err)
		}
		env := []string{"SKEIN_FAKE_LAUNCHCTL_DIR=" + d, "SKEIN_FAKE_LAUNCHCTL_FAULT=", "SKEIN_FAKE_LAUNCHCTL_CODESIGN="}
		job := filepath.Join(d, "jobs", "dev.skein.acme")
		target := "gui/501/dev.skein.acme"
		printed := func(state, more string) string {
			return target + " = {\n\tactive count = 1\n\tpath = " + p + "\n\tstate = " + state + "\n\targuments = {\n\t\tskein\n\t}\n" + more + "}\n"
		}
		steps := []struct {
			env  []string
			args []string
			want result
			file string // the job's file after, "" for none
		}{
			{nil, []string{"print", target}, result{"", "Could not find service \"dev.skein.acme\" in domain\n", 113}, ""},
			{nil, []string{"bootstrap", "gui/501", p}, result{}, p + "\n4242\n"},
			{nil, []string{"bootstrap", "gui/501", p}, result{"", "Bootstrap failed: 17: File exists\n", 17}, p + "\n4242\n"},
			{nil, []string{"print", target}, result{printed("running", "\tpid = 4242\n"), "", 0}, p + "\n4242\n"},
			{nil, []string{"kickstart", "-k", target}, result{}, p + "\n4243\n"},
			{[]string{"SKEIN_FAKE_LAUNCHCTL_CODESIGN=1"}, []string{"kickstart", "-k", target}, result{}, p + "\n0\nOS_REASON_CODESIGNING\n"},
			{nil, []string{"print", target}, result{printed("spawn scheduled", "\tlast exit reason = OS_REASON_CODESIGNING\n"), "", 0}, p + "\n0\nOS_REASON_CODESIGNING\n"},
			{nil, []string{"kickstart", target}, result{}, p + "\n1\n"},
			{[]string{"SKEIN_FAKE_LAUNCHCTL_FAULT=1"}, []string{"print", target}, result{"", "fake launchctl: error 141\n", 141}, p + "\n1\n"},
			{nil, []string{"bootout", target}, result{}, ""},
			{nil, []string{"bootout", target}, result{"", "Boot-out failed: 113: Could not find service\n", 113}, ""},
			{nil, []string{"kickstart", target}, result{"", "Could not find service\n", 113}, ""},
			{nil, []string{"bootstrap", "gui/501", p}, result{}, p + "\n4242\n"},
			{nil, []string{"bootout", "gui/501", p}, result{}, ""},
			{[]string{"SKEIN_FAKE_LAUNCHCTL_CODESIGN=1"}, []string{"bootstrap", "gui/501", p}, result{}, p + "\n0\nOS_REASON_CODESIGNING\n"},
			{[]string{"SKEIN_FAKE_LAUNCHCTL_PAUSED=1"}, []string{"kickstart", target}, result{}, p + "\n0\n"},
			{nil, []string{"kickstart", target}, result{}, p + "\n1\n"},
			{[]string{"SKEIN_FAKE_LAUNCHCTL_PAUSED=1"}, []string{"kickstart", target}, result{}, p + "\n1\n"},
			{nil, []string{"bootout", target}, result{}, ""},
			{nil, []string{"print-disabled", "gui/501"}, result{"disabled services = {\n}\n", "", 0}, ""},
			{nil, []string{"enable", target}, result{"", "fake launchctl: no such call: enable " + target + "\n", 64}, ""},
		}
		for i, s := range steps {
			if got := run(t, argv, append(env, s.env...), s.args...); got != s.want {
				t.Errorf("%s: step %d, launchctl %v: %+v, want %+v", impl, i, s.args, got, s.want)
			}
			b, err := os.ReadFile(job)
			if got := string(b); (err != nil) != (s.file == "") || got != s.file {
				t.Errorf("%s: step %d: the job's file is %q (%v), want %q", impl, i, got, err, s.file)
			}
		}
		b, err := os.ReadFile(filepath.Join(d, "calls.log"))
		if lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n"); err != nil || len(lines) != len(steps) || lines[1] != "bootstrap gui/501 "+p {
			t.Errorf("%s: calls.log: %q (%v)", impl, lines, err)
		}
		if got := run(t, argv, []string{"SKEIN_FAKE_LAUNCHCTL_DIR="}, "print", target); got.code == 0 || got.out != "" {
			t.Errorf("%s: with no folder: %+v", impl, got)
		}
	}
}
