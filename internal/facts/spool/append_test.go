//go:build machine

package spool

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// twoDay is the day both appenders write to.
var twoDay = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

// Two processes append 1,000 events each to one day file at once,
// through write.Append, and every line is whole and none is lost.
//
// What it costs when this fails: two hooks firing together cut each other's
// lines, and the index reads half an event or none.
func TestTwoProcessesAppendEveryLineWhole(t *testing.T) {
	dir := t.TempDir()
	const each = 1000
	var children []*exec.Cmd
	for i := range 2 {
		c := exec.Command(os.Args[0], "-test.run=^TestAppendingProcess$") //nolint:gosec // this test's own binary
		c.Env = append(testkit.Clean(os.Environ()), "SPOOL_APPEND_DIR="+dir, "SPOOL_APPEND_WHO="+strconv.Itoa(i), "SPOOL_APPEND_N="+strconv.Itoa(each))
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
	b, err := os.ReadFile(Day(dir, twoDay)) //nolint:gosec // the test's own temp folder
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for n, line := range bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n")) {
		e, err := Parse(line)
		if err != nil {
			t.Fatalf("line %d is not an event: %v: %q", n+1, err, line)
		}
		seen[e.Session] = true
	}
	if len(seen) != 2*each {
		t.Errorf("%d events read, want %d", len(seen), 2*each)
	}
}

// TestAppendingProcess is TestTwoProcessesAppendEveryLineWhole's child: it
// appends its events to the folder it is named.
func TestAppendingProcess(t *testing.T) {
	dir := os.Getenv("SPOOL_APPEND_DIR")
	if dir == "" {
		t.Skip("the child of TestTwoProcessesAppendEveryLineWhole")
	}
	n, _ := strconv.Atoi(os.Getenv("SPOOL_APPEND_N"))
	for i := range n {
		e := Event{Project: "acme", Kind: TurnEnd, TS: twoDay, Session: fmt.Sprintf("s%s-%d", os.Getenv("SPOOL_APPEND_WHO"), i)}
		if err := appendIn(dir, dir, e); err != nil {
			t.Fatal(err)
		}
	}
}

// A link at a day file's name is refused, the line goes nowhere, and
// the file the link names is left as it was.
//
// What it costs when this fails: a link planted in the spool folder turns a
// hook's append into a write to a file of the planter's choosing.
func TestAppendRefusesALinkAtTheDayFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(target, []byte("kept\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, Day(dir, twoDay)); err != nil {
		t.Fatal(err)
	}
	if err := appendIn(dir, dir, Event{Project: "acme", Kind: TurnEnd, TS: twoDay}); err == nil {
		t.Error("an append through a link at the day file was taken")
	}
	if b, _ := os.ReadFile(target); string(b) != "kept\n" { //nolint:gosec // the test's own temp folder
		t.Errorf("the link's target was written: %q", b)
	}
	if _, err := os.Lstat(Day(dir, twoDay)); errors.Is(err, os.ErrNotExist) {
		t.Error("the link was removed")
	}
}
