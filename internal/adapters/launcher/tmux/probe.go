package tmux

// The probe at a launcher's first start (#3462): tmux tells a crash from a
// clean end only by a dead pane's exit status, which State reads. psmux
// v3.4.0, the tmux a Windows PC finds, reports a pane that died with 7 as
// "1 0", so every crash would read as a clean end. One pane that exits 7 is
// asked once per launcher, and a tmux that reports anything else is refused.
// There is no second way to guess the code.

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

// probeCode is the status the probe's pane exits with.
const probeCode = "7"

// onWindows says the probe runs on a Windows PC, where psmux has no sh (#3462).
const onWindows = runtime.GOOS == "windows"

// probeArgv is the probe pane's command: it waits a moment, so remain-on-exit
// is set before it exits, then exits probeCode. A Unix tmux runs it through
// sh. psmux, the tmux a Windows PC finds, has no sh, so there cmd waits by
// one ping's second and exits.
func probeArgv(windows bool) []string {
	if windows {
		return []string{"cmd", "/c", "ping -n 2 127.0.0.1 >nul & exit " + probeCode}
	}
	return []string{"sh", "-c", "sleep 0.2; exit " + probeCode}
}

// probeWait is how long the probe waits for its pane to die, and probeEvery
// how often it looks: the pane sleeps a moment first, so remain-on-exit is
// set before it exits.
const probeWait, probeEvery = 5 * time.Second, 50 * time.Millisecond

// needed is the tmux that reports a dead pane's exit status.
const needed = "tmux 3.0 or later, or a psmux release after v3.4.0"

// probed is whether t's tmux reports a dead pane's exit status, asked once:
// nil when it does. A tmux that could not be asked is an error, and is
// asked again at the next start; one that answered wrongly is refused for
// the launcher's life.
func (t *Launcher) probed(ctx context.Context) error {
	if t.probeDone {
		return t.probeErr
	}
	return t.probe(ctx, probeArgv(onWindows))
}

// probe asks t's tmux once, its pane running argv, and keeps the answer.
func (t *Launcher) probe(ctx context.Context, argv []string) error {
	name := fmt.Sprintf("skein-probe-%d-%d", os.Getpid(), time.Now().UnixNano())
	if _, err := t.Run(ctx, append([]string{"tmux", "new-session", "-d", "-s", name, "--"}, argv...)); err != nil {
		return fmt.Errorf("asking tmux how it reports a dead pane: %w", err)
	}
	defer t.Run(ctx, []string{"tmux", "kill-session", "-t", exact(name)}) //nolint:errcheck // the probe's own session, gone or not
	if _, err := t.Run(ctx, []string{"tmux", "set-option", "-t", pane(name), "remain-on-exit", "on"}); err != nil {
		return fmt.Errorf("asking tmux how it reports a dead pane: %w", err)
	}
	var got string
	for end := time.Now().Add(probeWait); ; {
		out, err := t.Run(ctx, []string{"tmux", "list-panes", "-t", pane(name), "-F", "#{pane_dead} #{pane_dead_status}"})
		if err != nil {
			return fmt.Errorf("asking tmux how it reports a dead pane: %w", err)
		}
		got = strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
		if strings.HasPrefix(got, "1") || time.Now().After(end) {
			break
		}
		time.Sleep(probeEvery)
	}
	if !strings.HasPrefix(got, "1") {
		return fmt.Errorf("asking tmux how it reports a dead pane: its pane that exits %s still ran after %s", probeCode, probeWait)
	}
	t.probeDone = true
	if got != "1 "+probeCode {
		version := "its version unread"
		if out, err := t.Run(ctx, []string{"tmux", "-V"}); err == nil && strings.TrimSpace(string(out)) != "" {
			version = strings.TrimSpace(string(out))
		}
		t.probeErr = fmt.Errorf("not ready: the tmux on PATH (%s) reports a pane that exited %s as %q, so a crash would read as a clean end; skein needs %s", version, probeCode, got, needed)
	}
	return t.probeErr
}
