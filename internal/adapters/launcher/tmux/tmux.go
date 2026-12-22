package tmux

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Launcher is the built-in launcher: one tmux session per agent, named
// <project>_<agent>, labelled with the user options @skein-project and
// @skein-agent, and kept with remain-on-exit so a crash leaves its exit
// status. tmux is gone after a reboot, so persistence is the
// service manager's (LaunchdPlist).
type Launcher struct {
	Run spec.Runner
	// probeDone and hides are the probe's answer (probe.go), asked at the
	// first start and kept for the launcher's life: hides is why a dead
	// pane's status is unread, "" for a tmux that reports it.
	probeDone bool
	hides     string
}

// Name is "tmux".
func (*Launcher) Name() string { return "tmux" }

// Capabilities is what it can do: tmux hosts any command line and can type into it, labels
// its sessions, and owns no resume and no reboot.
func (*Launcher) Capabilities() spec.LauncherCaps {
	return spec.LauncherCaps{Argv: true, Send: true, Labels: true, Kept: "pane"}
}

// exact makes tmux match a session's whole name, never a prefix of another's,
// where a command takes a session (has-session, kill-session, attach-session).
func exact(name string) string { return "=" + name }

// pane is the same session where a command takes a pane or a window
// (set-option, send-keys, list-panes): "=name:", the session's current
// window. tmux 3.8 reads a bare "=name" there as a pane and finds none
// ("no such session: =acme_hub"), so every start failed after new-session
// had already run the agent, unlabelled.
func pane(name string) string { return exact(name) + ":" }

// exitMark is the user option Start sets on a session whose tmux the probe
// heard report a crash as 0, and State reads beside the pane: the session
// carries the fact, so a State in another process needs no probe of its own.
const exitMark = "@skein-exit"

// Start is tmux new-session, detached, in the command's folder, with its
// environment, then the labels and remain-on-exit on it.
func (t *Launcher) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	if err := t.probed(ctx); err != nil {
		return spec.Handle{}, err
	}
	name := c.Name
	if name == "" {
		name = spec.SessionName(project, agent)
	}
	argv := []string{"tmux", "new-session", "-d", "-s", name}
	if c.Dir != "" {
		argv = append(argv, "-c", c.Dir)
	}
	keys := make([]string, 0, len(c.Env))
	for k := range c.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		argv = append(argv, "-e", k+"="+c.Env[k])
	}
	argv = append(append(argv, "--"), homeArgv(c.Env, c.Argv)...)
	if _, err := t.Run(ctx, argv); err != nil {
		return spec.Handle{}, err
	}
	sets := [][]string{
		{"tmux", "set-option", "-t", pane(name), "@skein-project", project},
		{"tmux", "set-option", "-t", pane(name), "@skein-agent", agent},
		{"tmux", "set-option", "-t", pane(name), "remain-on-exit", "on"},
	}
	if t.hides != "" {
		// Before the labels: no List finds the session, so no State reads
		// its pane, until its 0 is marked as no clean end (R5).
		sets = slices.Insert(sets, 0, []string{"tmux", "set-option", "-t", pane(name), exitMark, "unread"})
	}
	for _, cmd := range sets {
		if _, err := t.Run(ctx, cmd); err != nil {
			// The session runs and carries no label, so no List would ever
			// find it: a start that failed would leave a session skein did
			// not start running (R2). It has had milliseconds, nothing to
			// save, so it is closed, though ctx ended meanwhile. One that
			// could not be closed runs on, and its handle says so.
			if _, kerr := t.Run(context.WithoutCancel(ctx), []string{"tmux", "kill-session", "-t", exact(name)}); kerr != nil && exitCode(kerr) <= 0 {
				return spec.NewHandle(t.Name(), agent, name, nil), fmt.Errorf("%w; closing the session it left: %w", err, kerr)
			}
			return spec.Handle{}, err
		}
	}
	return spec.NewHandle(t.Name(), agent, name, nil), nil
}

// Resume is not tmux's: a resume is a new start with the runtime's resume
// command line.
func (*Launcher) Resume(context.Context, spec.Handle, spec.Command) (spec.Handle, error) {
	return spec.Handle{}, spec.ErrNotSupported
}

// Close is kill-session, after has-session, so a closed session closes
// again without an error. tmux has no grace of its own: the caller has
// waited for the session to settle.
func (t *Launcher) Close(ctx context.Context, h spec.Handle, _ time.Duration) error {
	if err := spec.CheckHandle(t.Name(), h); err != nil {
		return err
	}
	if _, err := t.Run(ctx, []string{"tmux", "has-session", "-t", exact(h.Key)}); err != nil {
		if exitCode(err) > 0 {
			return nil
		}
		return err
	}
	_, err := t.Run(ctx, []string{"tmux", "kill-session", "-t", exact(h.Key)})
	return err
}

// Send types text literally and presses Enter.
func (t *Launcher) Send(ctx context.Context, h spec.Handle, text string) error {
	if err := spec.CheckHandle(t.Name(), h); err != nil {
		return err
	}
	if _, err := t.Run(ctx, []string{"tmux", "send-keys", "-t", pane(h.Key), "-l", text}); err != nil {
		return err
	}
	_, err := t.Run(ctx, []string{"tmux", "send-keys", "-t", pane(h.Key), "Enter"})
	return err
}

// Screen is the text h's pane shows, as capture-pane prints it.
func (t *Launcher) Screen(ctx context.Context, h spec.Handle) (string, error) {
	if err := spec.CheckHandle(t.Name(), h); err != nil {
		return "", err
	}
	out, err := t.Run(ctx, []string{"tmux", "capture-pane", "-p", "-t", pane(h.Key)})
	return string(out), err
}

// PressEnter presses Enter in h's pane.
func (t *Launcher) PressEnter(ctx context.Context, h spec.Handle) error {
	return step.Act(ctx, func(ctx context.Context) error { return t.pressEnter(ctx, h) })
}

func (t *Launcher) pressEnter(ctx context.Context, h spec.Handle) error {
	if err := spec.CheckHandle(t.Name(), h); err != nil {
		return err
	}
	_, err := t.Run(ctx, []string{"tmux", "send-keys", "-t", pane(h.Key), "Enter"})
	return err
}

// List is every tmux session whose @skein-project is project. A session
// whose name looks like the project's but has no label is not skein's.
func (t *Launcher) List(ctx context.Context, project string) ([]spec.Handle, error) {
	out, err := t.Run(ctx, []string{"tmux", "list-sessions", "-F", "#{session_name}\t#{@skein-project}\t#{@skein-agent}"})
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	var hs []spec.Handle
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 3 && f[1] == project && f[2] != "" {
			hs = append(hs, spec.NewHandle(t.Name(), f[2], f[0], nil))
		}
	}
	return hs, nil
}

// ListAll is every session tmux holds with skein's labels, of every
// project on the machine, for the machine cap. A session without both
// labels is not skein's and is not counted.
func (t *Launcher) ListAll(ctx context.Context) ([]spec.Labelled, error) {
	out, err := t.Run(ctx, []string{"tmux", "list-sessions", "-F", "#{session_name}\t#{@skein-project}\t#{@skein-agent}"})
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	var all []spec.Labelled
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 3 && f[1] != "" && f[2] != "" {
			all = append(all, spec.Labelled{Project: f[1], Handle: spec.NewHandle(t.Name(), f[2], f[0], nil)})
		}
	}
	return all, nil
}

// ListsAsOne marks ListAll as List's own ask over every project: one
// `tmux list-sessions`, which a round reads once (spec.OneAsker).
func (t *Launcher) ListsAsOne() {}

// State reads the pane: held while its process runs, gone with its exit
// status once remain-on-exit kept a dead one, gone when tmux has no such
// session, and unread when tmux could not be asked. A status other than 0 is
// the process's own. A 0 from a session that carries exitMark is its tmux's
// word for any end, a crash too, so Exit stays nil: unread, never 0 (R5).
func (t *Launcher) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	if err := spec.CheckHandle(t.Name(), h); err != nil {
		return spec.Holding{}, h, err
	}
	out, err := t.Run(ctx, []string{"tmux", "list-panes", "-t", pane(h.Key), "-F", "#{pane_dead} #{pane_dead_status} #{" + exitMark + "}"})
	switch {
	case err == nil:
	case exitCode(err) > 0:
		return spec.Holding{Is: spec.HoldGone}, h, nil
	default:
		return spec.Holding{Is: spec.HoldUnread}, h, err
	}
	f := strings.Fields(strings.SplitN(string(out), "\n", 2)[0])
	if len(f) == 0 {
		return spec.Holding{Is: spec.HoldUnread}, h, errors.New("tmux listed no pane for " + h.Key)
	}
	if f[0] != "1" {
		return spec.Holding{Is: spec.HoldHeld}, h, nil
	}
	hold := spec.Holding{Is: spec.HoldGone}
	if len(f) > 1 {
		if n, err := strconv.Atoi(f[1]); err == nil && (n != 0 || len(f) == 2) {
			hold.Exit = &n
		}
	}
	return hold, h, nil
}

// noServer is whether err is tmux's own word that no server runs, psmux's
// too, so a list is empty. Any other failure leaves it unread (R5).
func noServer(err error) bool {
	var e *ExitError
	if !errors.As(err, &e) || e.Status <= 0 {
		return false
	}
	if strings.Contains(e.Stderr, "no server running") {
		return true
	}
	// tmux's words where its socket is gone, or left by a server that is
	return strings.Contains(e.Stderr, "error connecting to") &&
		(strings.Contains(e.Stderr, "No such file or directory") || strings.Contains(e.Stderr, "Connection refused"))
}

// exitCode is the status a command exited with, -1 when err is not an exit.
func exitCode(err error) int {
	var e interface{ ExitCode() int }
	if errors.As(err, &e) {
		return e.ExitCode()
	}
	return -1
}
