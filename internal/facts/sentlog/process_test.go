//go:build machine

package sentlog

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// Two processes Add to one log at once, each under go-files' lock,
// and no count is lost: the next Add counts every one.
//
// Contract relied on: the rate guard's count is exact across a sender's
// hooks, which are processes of their own.
func TestTwoProcessesAddLoseNoCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents", "b", File)
	const each = 100
	var children []*exec.Cmd
	for i := range 2 {
		c := exec.Command(os.Args[0], "-test.run=^TestAddingProcess$") //nolint:gosec // this test's own binary
		c.Env = append(testkit.Clean(os.Environ()), "SENTLOG_PATH="+path, "SENTLOG_N="+strconv.Itoa(each))
		var out bytes.Buffer
		c.Stdout, c.Stderr = &out, &out
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("child %d: %s", i, out.String())
			}
		})
		children = append(children, c)
	}
	for i, c := range children {
		if err := c.Wait(); err != nil {
			t.Fatalf("child %d: %v", i, err)
		}
	}
	if n, err := Add(path, "hub", at, time.Hour, 10*each); err != nil || n != 2*each {
		t.Errorf("counted %d, want %d (%v)", n, 2*each, err)
	}
}

// TestAddingProcess is TestTwoProcessesAddLoseNoCount's child: it adds its
// sends to the log it is named.
func TestAddingProcess(t *testing.T) {
	path := os.Getenv("SENTLOG_PATH")
	if path == "" {
		t.Skip("the child of TestTwoProcessesAddLoseNoCount")
	}
	n, _ := strconv.Atoi(os.Getenv("SENTLOG_N"))
	for range n {
		if _, err := Add(path, "hub", at, time.Hour, 10*n); err != nil {
			t.Fatal(err)
		}
	}
}
