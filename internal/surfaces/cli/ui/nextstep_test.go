package ui

import (
	"os"
	"strings"
	"testing"
)

// The two failures somebody new meets most end in what to type, as Rook has
// every failure do.
//
// What it costs when this fails: a command run as yourself says "permission
// denied" and stops, and the person who has just learned what ssh is does not
// know that sudo is the answer.
func TestTheCommonFailuresSayWhatToTypeNext(t *testing.T) {
	args := []string{"skein", "audit", "--for", "1m"}
	for _, c := range []struct {
		msg  string
		euid int
		want string
	}{
		{"could not read the processes: open /box/1/task: permission denied", 1000, "sudo skein audit --for 1m"},
		{"permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock", 1000, "log out and back in"},
		{"Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?", 0, "sudo systemctl start docker"},
	} {
		if got := nextStep(c.msg, c.euid, args); !strings.Contains(got, c.want) {
			t.Errorf("%q (euid %d): %q, want it to say %q", c.msg, c.euid, got, c.want)
		}
	}
}

// The negative halves: no advice where it would be wrong or said already.
//
// What it costs when this fails: root is told to use sudo, which it is
// already; or a message that says what to do is followed by a second one.
func TestNoAdviceWhereItWouldBeWrongOrRepeated(t *testing.T) {
	args := []string{"skein", "tune", "cpu", "--apply"}
	for _, c := range []struct {
		msg  string
		euid int
	}{
		{"open /box/skein-cpu.conf: permission denied", 0},
		{"setting up the machine needs root. Run it again as: sudo skein fleet init", 1000},
		{"there is no tuning called cpus; there are cpu, network, healthchecks", 1000},
	} {
		if got := nextStep(c.msg, c.euid, args); got != "" {
			t.Errorf("%q (euid %d) got advice: %q", c.msg, c.euid, got)
		}
	}
}

// Die prints the advice under the error, on stderr.
func TestDiePrintsTheNextStepUnderTheError(t *testing.T) {
	if os.Geteuid() <= 0 {
		t.Skip("the root-only advice is for an account that is not root; this runs as root or on Windows")
	}
	plainStreams(t)
	out := capture(t, &os.Stderr, func() { Die("open /box/1/stat: permission denied") }) //nolint:forbidigo // the stream Die writes to
	if !strings.Contains(out, "error:") || !strings.Contains(out, "sudo skein") {
		t.Errorf("stderr:\n%s", out)
	}
}
