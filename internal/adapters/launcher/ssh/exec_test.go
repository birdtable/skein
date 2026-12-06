package ssh

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fakeSSH points SKEIN_SSH at skein's ssh stand-in, with a state folder of
// the test's own, and returns that folder.
func fakeSSH(t *testing.T) string {
	t.Helper()
	p := standin.Place(t, isolate.TempDir(t), "ssh")
	dir := isolate.TempDir(t)
	t.Setenv("SKEIN_SSH", p)
	t.Setenv("SKEIN_FAKE_SSH_DIR", dir)
	return dir
}

// Under go test the runner never reaches the machine's ssh: without
// SKEIN_SSH it refuses, a relative SKEIN_SSH is refused, and nothing but ssh
// is run at all.
//
// What it costs when this fails: a test run opens a connection to a real
// machine on the developer's network.
func TestFakeOnly(t *testing.T) {
	ctx := t.Context()
	t.Setenv("SKEIN_SSH", "")
	if _, err := Exec(ctx, Argv("box")); !errors.Is(err, ErrSSHInTest) {
		t.Errorf("no SKEIN_SSH: %v", err)
	}
	t.Setenv("SKEIN_SSH", "fake/ssh")
	if _, err := Exec(ctx, Argv("box")); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("relative: %v", err)
	}
	for _, argv := range [][]string{nil, {"sh", "-c", "true"}, {"tmux", "ls"}, {"scp", "a", "box:b"}} {
		if _, err := Exec(ctx, argv); !errors.Is(err, ErrNotSSH) {
			t.Errorf("%v: %v", argv, err)
		}
	}
}

// A call reaches the fake with ssh's fixed options and the host and command
// after "--", and the fake's answer and failure come back as the runner's:
// stdout as output, a non-zero exit as an ExitError with its status.
//
// What it costs when this fails: skein asks a host something with an option
// that lets ssh prompt a person, or reads a refused connection as an answer.
func TestExecRunsTheFakeUnderTheFixedOptions(t *testing.T) {
	dir := fakeSSH(t)
	out, err := Exec(t.Context(), Argv("box", "skein", "status"))
	if err != nil || !strings.Contains(string(out), "box") {
		t.Fatalf("a call: %q, %v", out, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		t.Fatal(err)
	}
	want := "-o BatchMode=yes -o ConnectTimeout=10 -- box skein status"
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, []string{want}) {
		t.Errorf("the fake was sent %q, want %q", got, want)
	}
	t.Setenv("SKEIN_FAKE_SSH_FAIL", "down")
	_, err = Exec(t.Context(), Argv("down", "true"))
	if ee, ok := errors.AsType[*ExitError](err); !ok || ee.Status != 255 {
		t.Errorf("an unreachable host: %v, want an ExitError with 255", err)
	}
}

// Probe's argv holds ssh to the host keys already known, in batch mode, and the host and the
// command come after "--".
//
// What it costs when this fails: doctor's probe of a host accepts a new key, or a host that
// begins with a dash is read as an option.
func TestArgvStrictRefusesAKeyItDoesNotKnow(t *testing.T) {
	t.Parallel()
	argv := ArgvStrict("-box", "true")
	for _, want := range []string{"BatchMode=yes", "StrictHostKeyChecking=yes"} {
		if !slices.Contains(argv, want) {
			t.Errorf("%v lacks %s", argv, want)
		}
	}
	if i := slices.Index(argv, "--"); i < 0 || argv[i+1] != "-box" || argv[i+2] != "true" {
		t.Errorf("%v: host and command are not after --", argv)
	}
}
