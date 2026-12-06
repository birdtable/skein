package proc

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	goproc "github.com/birdtable/go-proc/proc"
)

// A session's start text, written from its process, matches that process;
// a pid given to another process later, started at another time, does not
// (#3544), on macOS by lstart and on Linux by clock ticks.
func TestABindingMatchesItsProcessAndNotAReusedPid(t *testing.T) {
	t.Parallel()
	b, err := goproc.StartOf(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	text := FormatStart(b)
	if text == "" || !StartMatches(text, b) || !StartMatches("  "+strings.ReplaceAll(text, " ", "  ")+"\n", b) {
		t.Fatalf("this process's own start %q does not match it", text)
	}
	got, err := Start(os.Getpid())
	if err != nil || got != text {
		t.Errorf("Start = %q, %v; want %q", got, err, text)
	}
	if n, ok := b.Ticks(); ok {
		if StartMatches(strconv.FormatUint(n+1, 10), b) {
			t.Error("a later tick matched")
		}
	} else if StartMatches(b.Time().UTC().Add(time.Second).Format(lstart), b) || StartMatches(b.Time().UTC().Add(-time.Second).Format(lstart), b) {
		t.Error("a start a second away matched: a reused pid would read as the session")
	}
	if StartMatches("", b) || StartMatches(text, goproc.Born{}) || FormatStart(goproc.Born{}) != "" {
		t.Error("an empty text or the zero Born matched")
	}
}

// A child handed a secret argument: nothing the table records holds it.
func TestTheTableRecordsNoArgument(t *testing.T) {
	t.Parallel()
	const marker = "zz-argument-marker-3544"
	c := exec.CommandContext(t.Context(), "sleep", "30", marker)
	if err := c.Start(); err != nil {
		t.Skip("no sleep to start:", err)
	}
	defer func() { _ = c.Process.Kill(); _ = c.Wait() }()
	tb, err := ReadTable()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := tb[c.Process.Pid]
	if !ok {
		t.Fatalf("the child %d is not in the table", c.Process.Pid)
	}
	for _, f := range []string{p.Name, p.Start} {
		if strings.Contains(f, marker) {
			t.Errorf("the table recorded the argument: %+v", p)
		}
	}
}
