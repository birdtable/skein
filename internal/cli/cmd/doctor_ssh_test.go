package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
)

// Where machine.toml chooses the ssh launcher, doctor lists the host's checks, asked through the
// probe the wiring hands in and nothing else; with no ssh launcher it asks nothing and the report
// holds no ssh entry, so its --json and goldens are as they were (#4424).
//
// What it costs when this fails: doctor names no host a person's agents will start on, or runs ssh
// on a machine that never chose it.
func TestDoctorListsTheSSHHostOnlyWhereMachineTomlChoseIt(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams and writes the config home
	p := newProject(t, twoAgentsOnTmux())
	asked := 0
	swap(t, &SSHProbe, func(_ context.Context, host string, remote ...string) (string, int, string, error) {
		asked++
		if host != "box" {
			t.Errorf("asked host %q", host)
		}
		if remote[0] == "true" {
			return "", 255, "No ED25519 host key is known for box and you have requested strict checking.\nHost key verification failed.\n", nil
		}
		return "", 0, "", nil
	})
	if r := ReadDoctor(context.Background(), time.Now, p.file); len(r.SSH) != 0 || asked != 0 {
		t.Fatalf("no ssh launcher: %+v, asked %d", r.SSH, asked)
	}
	writeMachine(t, "[launcher]\nkind = \"ssh\"\nhost = \"box\"\n")
	r := ReadDoctor(context.Background(), time.Now, p.file)
	if len(r.SSH) != 1 || r.SSH[0].Host != "box" || asked != 1 {
		t.Fatalf("ssh launcher: %+v, asked %d", r.SSH, asked)
	}
	var key doctor.SSHCheck
	for _, c := range r.SSH[0].Checks {
		if c.Name == doctor.SSHHostKey {
			key = c
		}
	}
	if key.OK || !strings.Contains(key.Fix, "ssh-keyscan -t ed25519 box") {
		t.Errorf("an unknown key: %+v", key)
	}
}

// writeMachine puts body in the test's own config home as machine.toml.
func writeMachine(t *testing.T, body string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "skein")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "machine.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
