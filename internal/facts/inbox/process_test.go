//go:build machine

package inbox

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Two processes post 500 notes each to one inbox at once, through
// write.Append, and every note is held, whole, once.
//
// What it costs when this fails: two senders at once cut or lose a note.
func TestTwoProcessesPostLoseNoNote(t *testing.T) {
	state := t.TempDir()
	const each = 500
	var children []*exec.Cmd
	for i := range 2 {
		c := exec.Command(os.Args[0], "-test.run=^TestPostingProcess$") //nolint:gosec // this test's own binary
		c.Env = append(testkit.Clean(os.Environ()), "INBOX_POST_STATE="+state, "INBOX_POST_WHO="+strconv.Itoa(i), "INBOX_POST_N="+strconv.Itoa(each))
		c.Stdout, c.Stderr = os.Stderr, os.Stderr
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, c)
	}
	for _, c := range children {
		if err := c.Wait(); err != nil {
			t.Fatalf("a poster: %v", err)
		}
	}
	notes, mark, err := Held(paths.Dirs{State: state}, "acme", "hub")
	if err != nil || mark != 2*each {
		t.Fatalf("held: %d lines, %v, want %d", mark, err, 2*each)
	}
	seen := map[string]bool{}
	for _, n := range notes {
		seen[n.ID] = true
	}
	if len(notes) != 2*each || len(seen) != 2*each {
		t.Errorf("%d notes, %d of them apart, want %d", len(notes), len(seen), 2*each)
	}
}

// TestPostingProcess is one poster of TestTwoProcessesPostLoseNoNote, run
// as a child; alone it does nothing.
func TestPostingProcess(t *testing.T) {
	who, n := os.Getenv("INBOX_POST_WHO"), os.Getenv("INBOX_POST_N")
	if who == "" {
		t.Skip("a child of TestTwoProcessesPostLoseNoNote")
	}
	t.Setenv("XDG_STATE_HOME", os.Getenv("INBOX_POST_STATE")) // the child's Main gives it a state folder of its own
	count, _ := strconv.Atoi(n)
	for i := range count {
		id := fmt.Sprintf("send-%s-%d", who, i)
		if err := Post(paths.Dirs{State: os.Getenv("INBOX_POST_STATE")}, "acme", "hub", Note{ID: id, At: time.Now(), From: "builder-" + who, Text: "note " + id}); err != nil {
			t.Fatal(err)
		}
	}
}
