// Package jobwaitprobe is a throwaway measurement.
package jobwaitprobe

import (
	"bufio"
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// TestJobWaitProbe runs the commands' whole package once, as the hosted run
// does, and prints what the job's steps took. It fails so its output is kept.
func TestJobWaitProbe(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-v", "-timeout=8m", "../../cli/cmd").CombinedOutput()
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		l := sc.Text()
		if strings.Contains(l, "PROBE") || strings.HasPrefix(l, "--- FAIL") || strings.HasPrefix(l, "ok") || strings.HasPrefix(l, "FAIL") || strings.Contains(l, "build failed") {
			t.Log(l)
		}
	}
	t.Errorf("the probe ran: %v", err)
}
