//go:build cgo

package store

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/load"
	"github.com/birdtable/go-testkit"
)

// killAt is the one kill at a point of skein's tests, written here until
// go-testkit's RerunKillAt is tagged, which replaces it. It reruns this test
// binary as testkit.Rerun does: a child that runs testkit.HelperTest alone,
// in testkit.Clean's environment, given args through testkit.Helper. It
// reads what the child prints until a line starts with marker, kills the
// child there, and returns what the child printed. The child is killed at
// the point it names, as a crash would end it, never asked to stop. A child
// that ends before it prints marker, or is not ended by the kill, fails t.
func killAt(t *testing.T, marker string, args ...string) string {
	t.Helper()
	perCPU := 0.0 // unread: the wait is stretched for race alone
	if l, err := load.Read(); err == nil && l.CPUs > 0 {
		perCPU = l.One / float64(l.CPUs)
	}
	wait := testkit.Scale(t, time.Minute, 5, perCPU)
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	given, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd := osexec.CommandContext(ctx, self, "-test.run=^"+testkit.HelperTest+"$", "-test.count=1", "-test.v", //nolint:gosec // this test binary itself, with literal arguments
		"-test.timeout="+(wait+10*time.Second).String())
	cmd.Env = append(testkit.Clean(os.Environ()), "TESTKIT_HELPER="+string(given))
	cmd.WaitDelay = 10 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	lines, hit, killed := bufio.NewScanner(out), false, false
	for !hit && lines.Scan() {
		said.WriteString(lines.Text() + "\n")
		if strings.HasPrefix(lines.Text(), marker) {
			hit = true
			if err := cmd.Process.Kill(); err != nil {
				t.Errorf("kill the child at %q: %v", marker, err)
			} else {
				killed = true
			}
		}
	}
	if _, err := io.Copy(&said, out); err != nil {
		t.Logf("the child's output after the kill: %v", err)
	}
	ended := cmd.Wait()
	if !hit {
		t.Fatalf("the child ended (%v) before it printed %q:\n%s%s", ended, marker, said.String(), stderr.String())
	}
	sig, ok := testkit.Signal(ended)
	byKill := ok && sig == os.Kill
	if filepath.VolumeName(self) != "" { // Windows has no signals: a killed process ends with status 1, as a failed test does, which says so
		var status *osexec.ExitError
		byKill = killed && errors.As(ended, &status) && status.ExitCode() == 1 && !strings.Contains(said.String(), "FAIL")
	}
	if !byKill {
		t.Fatalf("killed at %q, the child ended %v, not by the kill:\n%s%s", marker, ended, said.String(), stderr.String())
	}
	return said.String()
}
