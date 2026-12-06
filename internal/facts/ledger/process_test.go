//go:build machine

package ledger

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A child of TestTwoProcessesAppendOneChain, named by its environment, is
// one appender and runs no test.
func init() {
	asChild = func() (int, bool) {
		state := os.Getenv("LEDGER_APPEND_STATE")
		if state == "" {
			return 0, false
		}
		return appendAsChild(state, os.Getenv("LEDGER_APPEND_WHO"), os.Getenv("LEDGER_APPEND_N")), true
	}
}

// appendAsChild appends n lines to the ledger in state, as builder-<who>,
// and is the child's exit code; what failed is in childErr's file.
func appendAsChild(state, who, n string) int {
	count, err := strconv.Atoi(n)
	for i := 0; err == nil && i < count; i++ {
		err = Append(paths.Dirs{State: state}, started("builder-"+who))
	}
	if err == nil {
		return 0
	}
	_ = os.WriteFile(childErr(state, who), []byte(err.Error()), 0o600)
	return 1
}

// childErr is the file a child who writes its failure to, beside the ledger.
func childErr(state, who string) string { return filepath.Join(state, "appender-"+who+".err") }

// Two processes append 1,000 lines each to one ledger at once, and the
// ledger is one chain: seq 1 to 2,000 with no gap, each prev_hash the line
// before's hash.
//
// What it costs when this fails: a hook and a command that append at the
// same moment fork the chain, and every line after reads as broken.
func TestTwoProcessesAppendOneChain(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	const each = 1000
	var children []*exec.Cmd
	for i := range 2 {
		c := exec.CommandContext(t.Context(), os.Args[0]) //nolint:gosec // this test's own binary
		c.Env = append(testkit.Clean(os.Environ()), "LEDGER_APPEND_STATE="+state, "LEDGER_APPEND_WHO="+strconv.Itoa(i), "LEDGER_APPEND_N="+strconv.Itoa(each))
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, c)
	}
	for i, c := range children {
		if err := c.Wait(); err != nil {
			msg, _ := os.ReadFile(childErr(state, strconv.Itoa(i)))
			t.Fatalf("an appender: %v: %s", err, msg)
		}
	}
	lines := logLines(t, paths.Dirs{State: state})
	if len(lines) != 2*each {
		t.Fatalf("%d lines, want %d", len(lines), 2*each)
	}
	checkChain(t, lines)
}

// Append finds the head from the log's end whatever the log's size: a log
// of 64 GiB, a hole then one chained line, takes a line in well under the
// seconds a read from its start would take.
//
// What it costs when this fails: every action's line costs a read of the
// whole ledger, and a hook's budget runs out as the ledger grows.
func TestAppendReadsOnlyTheTail(t *testing.T) {
	t.Parallel()
	d := appendDirs(t)
	if err := Append(d, started("hub")); err != nil {
		t.Fatal(err)
	}
	head := logLines(t, d)[0]
	p := filepath.Join(d.State, FileName)
	if err := os.Truncate(p, 0); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	const hole = 64 << 30
	if _, err := f.WriteAt(append([]byte{'\n'}, append(head, '\n')...), hole); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := Append(d, started("builder-2")); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("an append to a 64 GiB log took %s", took)
	}
	tail := readTail(t, p, 2*MaxLine)
	var l Line
	if err := json.Unmarshal(tail[len(tail)-1], &l); err != nil || l.Seq != 2 || l.PrevHash != headHash(t, head) {
		t.Errorf("the line after a 64 GiB log is %s (%v), want seq 2 on the line before", tail[len(tail)-1], err)
	}
}

// readTail is the whole lines in the last n bytes of the file at p.
func readTail(t *testing.T, p string, n int64) [][]byte {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, n)
	k, err := f.ReadAt(b, st.Size()-n)
	if err != nil && k != len(b) {
		t.Fatal(err)
	}
	return bytes.Split(bytes.Trim(b, "\x00\n"), []byte("\n"))
}

// headHash is the hash a written line carries.
func headHash(t *testing.T, b []byte) string {
	t.Helper()
	var l Line
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	return l.Hash
}
