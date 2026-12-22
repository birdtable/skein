package tmux

// The probe at a launcher's first start: tmux tells a crash from a clean end
// only by a dead pane's exit status, which State reads. psmux v3.4.0, the
// tmux a Windows PC finds, reports a pane that died with 7 as "1 0", so every
// crash would read as a clean end. One pane that exits 7 is asked once per
// launcher. A tmux that reports anything else still hosts sessions: Start
// marks each (exitMark), and State leaves a marked session's 0 unread. There
// is no second way to guess the code.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// probeCode is the status the probe's pane exits with.
const probeCode = "7"

// probeCommand is the probe pane's command, one string, which tmux runs
// through its own default shell: sh on Unix, and on a Windows PC whatever
// psmux runs, where there is no sh. "exit 7" reads the same in sh, cmd and
// PowerShell, so the probe names no system. The pane is respawned into it
// once remain-on-exit is set, so it needs no wait of its own first.
const probeCommand = "exit " + probeCode

// probeWait is how long the probe waits for its pane to die, and probeEvery
// how often it looks.
const probeWait, probeEvery = 5 * time.Second, 50 * time.Millisecond

// needed is the tmux that reports a dead pane's exit status.
const needed = "tmux 3.0 or later, or a psmux release after v3.4.0"

// probed asks t's tmux once whether it reports a dead pane's exit status, and
// is nil once it has answered either way. A tmux that could not be asked is
// an error, and is asked again at the next start.
func (t *Launcher) probed(ctx context.Context) error {
	if t.probeDone {
		return nil
	}
	return t.probe(ctx, probeCommand)
}

// HidesExit is why the sessions t starts end with their status unread, ""
// for a tmux that reports it or has not been asked: t asks at its first start.
func (t *Launcher) HidesExit() string { return t.hides }

// probe asks t's tmux once, its pane respawned into command, and keeps the
// answer. The session starts on tmux's default shell, remain-on-exit is set,
// and only then does the pane run command, so its death is never missed.
func (t *Launcher) probe(ctx context.Context, command string) error {
	name := fmt.Sprintf("skein-probe-%d-%d", os.Getpid(), time.Now().UnixNano())
	if _, err := t.Run(ctx, []string{"tmux", "new-session", "-d", "-s", name}); err != nil {
		return fmt.Errorf("asking tmux how it reports a dead pane: %w", err)
	}
	defer t.Run(ctx, []string{"tmux", "kill-session", "-t", exact(name)}) //nolint:errcheck // the probe's own session, gone or not
	if _, err := t.Run(ctx, []string{"tmux", "set-option", "-t", pane(name), "remain-on-exit", "on"}); err != nil {
		return fmt.Errorf("asking tmux how it reports a dead pane: %w", err)
	}
	if _, err := t.Run(ctx, []string{"tmux", "respawn-pane", "-k", "-t", pane(name), command}); err != nil {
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
			version = strings.Join(strings.Fields(string(out)), " ")
		}
		t.hides = fmt.Sprintf("the tmux on PATH (%s) reports a pane that exited %s as %q, so how a session ended is unread; %s reports it", version, probeCode, got, needed)
	}
	return nil
}
