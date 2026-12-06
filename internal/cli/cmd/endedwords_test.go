package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// stopWords runs one stop of builder, in a project of its own, and returns
// what it printed, its exit and the whole ledger. ends says whether the
// session ends during the wait, undelivered: a crash or a close by hand.
func stopWords(t *testing.T, ends bool) (out string, code int, ledgerText string) {
	t.Helper()
	p := newProject(t, oneBuilder)
	r := &retiring{Launcher: p.fake}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return r, nil })
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	dryRun(t, false)
	var ended <-chan struct{}
	if ends {
		ended = endOnRequest(p, "acme", "builder")
	} else {
		tellNextRequest("acme", "builder")
	}
	out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if ended != nil {
		<-ended
	}
	return out, code, strings.Join(lines(t), "\n")
}

// The control: a session that stood down says so, in what the stop
// prints and in the ledger.
//
// What it costs when this fails: the words for a clean stand-down are lost,
// and an operator cannot tell it from one that was not.
func TestACleanStandDownIsSaidToBeOne(t *testing.T) {
	out, code, log := stopWords(t, false)
	if code != 0 {
		t.Fatalf("a clean stop: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "builder stood down clean, pushed, and is closed") || !strings.Contains(out, "builder  stood down clean") {
		t.Errorf("the stop does not say it stood down clean:\n%s", out)
	}
	if !strings.Contains(log, "closed builder: closed: stood down clean") {
		t.Errorf("the ledger does not say it stood down clean:\n%s", log)
	}
}

// A session that ended during the wait, closed by hand or crashed,
// is not retired, and the stop says the same of it: not that it
// stood down clean, in what it prints or in the ledger, beside "not stood
// down". One reading decides both.
//
// What it costs when this fails: the summary and the ledger tell an
// operator that an agent stood down when it did not, next to a line that
// says it did not.
func TestASessionThatEndedDuringTheWaitIsNotSaidToHaveStoodDown(t *testing.T) {
	out, code, log := stopWords(t, true)
	if code != 0 {
		t.Fatalf("the stop of a session that ended: exit %d\n%s", code, out)
	}
	if strings.Contains(out, "stood down clean") {
		t.Errorf("the stop says a session that ended stood down clean:\n%s", out)
	}
	if strings.Contains(log, "stood down clean") {
		t.Errorf("the ledger says a session that ended stood down clean:\n%s", log)
	}
	const words = "its session ended during the wait, before it stood down"
	if !strings.Contains(out, words) || !strings.Contains(log, "closed builder: "+words) || strings.Contains(log, "closed: "+words) {
		t.Errorf("the words for a session that ended are missing (out, then ledger):\n%s\n%s", out, log)
	}
	if !strings.Contains(out, "builder's workspace is left") || !strings.Contains(out, "not stood down") {
		t.Errorf("the workspace is not left, or not said to be:\n%s", out)
	}
}
