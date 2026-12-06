package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Launcher hosts each agent in the tmux of another machine, reached by ssh:
// that machine's own tmux holds the session, under the same name, labels and
// remain-on-exit as the tmux launcher's, and this is only the transport.
// Every tmux command goes as one remote line (Line), after ssh's fixed
// options (Argv), through Run. A host ssh cannot reach is unread: its
// sessions are listed as unread and never as none, each agent's state is
// unread and never gone (R5), and a start there is refused (R4).
//
// The remote tmux is not probed for how it reports a dead pane, as the tmux
// launcher's is (#3462): that probe is for psmux on a Windows PC, and a
// machine reached by ssh runs a Unix tmux and a POSIX login shell.
type Launcher struct {
	// Host is the machine new sessions start on, as ssh names it: a name
	// from the person's ssh config, or user@host.
	Host string
	// Run runs ssh; nil is Exec.
	Run spec.Runner
}

// handleState is what a handle keeps of its session beside the tmux name:
// the host it runs on, so a later call reaches it there.
type handleState struct {
	Host string `json:"host"`
}

// ErrUnreachable is a host ssh could not connect to (its own exit 255): what
// that host holds is unread, never read as empty.
var ErrUnreachable = errors.New("ssh could not reach the host, so what it holds is unread")

// listFormat is list-sessions' line: a session's name and its two labels.
const listFormat = "#{session_name}\t#{@skein-project}\t#{@skein-agent}"

// Name is "ssh".
func (*Launcher) Name() string { return "ssh" }

// Capabilities is tmux's, on another machine: it hosts any command line, types
// into it and labels it. Nothing of it is on this disk (Remote), and the
// account's config home is a folder of this machine's, which the remote one
// does not have (NoAccount).
func (*Launcher) Capabilities() spec.LauncherCaps {
	return spec.LauncherCaps{Argv: true, Send: true, Labels: true, Remote: true, NoAccount: true, Kept: "pane"}
}

// tmux runs tmux with argv on host, as one quoted remote line. ssh's own
// 255 is ErrUnreachable and carries no exit status, so no caller reads it as
// tmux's "no such session".
func (l *Launcher) tmux(ctx context.Context, host string, argv ...string) ([]byte, error) {
	run := l.Run
	if run == nil {
		run = Exec
	}
	out, err := run(ctx, Argv(host, Line(append([]string{"tmux"}, argv...))))
	if ee, ok := errors.AsType[*ExitError](err); ok && ee.Status == 255 {
		return nil, fmt.Errorf("%s: %w (%s)", host, ErrUnreachable, strings.TrimSpace(ee.Stderr))
	}
	return out, err
}

// hostOf is the host h's session runs on, after the handle's own checks.
func (l *Launcher) hostOf(h spec.Handle) (string, error) {
	if err := spec.CheckHandle(l.Name(), h); err != nil {
		return "", err
	}
	var s handleState
	if len(h.State) > 0 {
		if err := json.Unmarshal(h.State, &s); err != nil {
			return "", fmt.Errorf("ssh's handle for %s: %w", h.Agent, err)
		}
	}
	if s.Host == "" {
		return "", fmt.Errorf("ssh's handle for %s names no host", h.Agent)
	}
	return s.Host, nil
}

// exact makes tmux match a session's whole name; pane is the same session
// where a command takes a pane (the tmux launcher's exact and pane).
func exact(name string) string { return "=" + name }
func pane(name string) string  { return exact(name) + ":" }

// Start is new-session on Host, detached, in the command's folder, with its
// environment, then the labels and remain-on-exit, each one remote line. A
// session the labels did not reach is closed, as the tmux launcher's is: no
// List would ever find it (R2).
func (l *Launcher) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	if l.Host == "" {
		return spec.Handle{}, errors.New("the ssh launcher names no host to start on")
	}
	name := c.Name
	if name == "" {
		name = spec.SessionName(project, agent)
	}
	argv := []string{"new-session", "-d", "-s", name}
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
	if _, err := l.tmux(ctx, l.Host, argv...); err != nil {
		return spec.Handle{}, fmt.Errorf("starting %s on %s: %w", agent, l.Host, err)
	}
	for _, set := range [][]string{
		{"set-option", "-t", pane(name), "@skein-project", project},
		{"set-option", "-t", pane(name), "@skein-agent", agent},
		{"set-option", "-t", pane(name), "remain-on-exit", "on"},
	} {
		if _, err := l.tmux(ctx, l.Host, set...); err != nil {
			_, _ = l.tmux(ctx, l.Host, "kill-session", "-t", exact(name)) //nolint:errcheck // the label's error is the one reported
			return spec.Handle{}, fmt.Errorf("labelling %s on %s: %w", agent, l.Host, err)
		}
	}
	return spec.NewHandle(l.Name(), agent, name, handleState{Host: l.Host}), nil
}

// homeArgv is argv run through env -u where env sets no config home, so a
// remote tmux server begun with CLAUDE_CONFIG_DIR does not hand it on (the
// tmux launcher's homeArgv, G-093).
func homeArgv(env map[string]string, argv []string) []string {
	if _, set := env[spec.ConfigDirVar]; set || len(argv) == 0 {
		return argv
	}
	return append([]string{"env", "-u", spec.ConfigDirVar}, argv...)
}

// Resume is not tmux's: a resume is a new start.
func (*Launcher) Resume(context.Context, spec.Handle, spec.Command) (spec.Handle, error) {
	return spec.Handle{}, spec.ErrNotSupported
}

// Close is kill-session on h's host, after has-session, so a closed session
// closes again without an error.
func (l *Launcher) Close(ctx context.Context, h spec.Handle, _ time.Duration) error {
	host, err := l.hostOf(h)
	if err != nil {
		return err
	}
	if _, err := l.tmux(ctx, host, "has-session", "-t", exact(h.Key)); err != nil {
		if exitCode(err) > 0 {
			return nil
		}
		return err
	}
	_, err = l.tmux(ctx, host, "kill-session", "-t", exact(h.Key))
	return err
}

// CloseSettled is Close after R3's check, and never of a session without
// skein's labels on h's host (R2); an unreachable host closes nothing.
func (l *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	if err := s.Check(); err != nil {
		return err
	}
	host, err := l.hostOf(h)
	if err != nil {
		return err
	}
	outs, err := l.outside(ctx, host)
	if err != nil {
		return err
	}
	if err := spec.RefuseOutside(outs, h); err != nil {
		return err
	}
	return spec.CloseSettledOf(ctx, l, h, grace, s)
}

// Send types text literally into h's pane and presses Enter.
func (l *Launcher) Send(ctx context.Context, h spec.Handle, text string) error {
	host, err := l.hostOf(h)
	if err != nil {
		return err
	}
	if _, err := l.tmux(ctx, host, "send-keys", "-t", pane(h.Key), "-l", text); err != nil {
		return err
	}
	_, err = l.tmux(ctx, host, "send-keys", "-t", pane(h.Key), "Enter")
	return err
}

// sessions is every session host's tmux lists, a line each split in three;
// none where no server runs there.
func (l *Launcher) sessions(ctx context.Context, host string) ([][]string, error) {
	out, err := l.tmux(ctx, host, "list-sessions", "-F", listFormat)
	if err != nil {
		if exitCode(err) > 0 {
			return nil, nil // no tmux server running there: no sessions
		}
		return nil, err
	}
	var rows [][]string
	for line := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 || f[0] == "" {
			return nil, fmt.Errorf("tmux on %s listed %q, which is not a session", host, line)
		}
		rows = append(rows, f)
	}
	return rows, nil
}

// List is every session on Host whose @skein-project is project, by its
// labels. An unreachable host is an error, never an empty list (R5).
func (l *Launcher) List(ctx context.Context, project string) ([]spec.Handle, error) {
	rows, err := l.sessions(ctx, l.Host)
	if err != nil {
		return nil, err
	}
	var hs []spec.Handle
	for _, f := range rows {
		if f[1] == project && f[2] != "" {
			hs = append(hs, spec.NewHandle(l.Name(), f[2], f[0], handleState{Host: l.Host}))
		}
	}
	return hs, nil
}

// Outside is every session on Host without both skein labels; an
// unreachable host is ErrOutsideUnread and no list.
func (l *Launcher) Outside(ctx context.Context, _ string) ([]spec.Outside, error) {
	return l.outside(ctx, l.Host)
}

func (l *Launcher) outside(ctx context.Context, host string) ([]spec.Outside, error) {
	rows, err := l.sessions(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(l.Name()), err)
	}
	var outs []spec.Outside
	for _, f := range rows {
		if f[1] == "" || f[2] == "" {
			outs = append(outs, spec.Outside{Launcher: l.Name(), Key: f[0], Name: f[0]})
		}
	}
	return outs, nil
}

// State reads h's pane on its host: held while its process runs, gone with
// its exit status once remain-on-exit kept a dead one, gone when tmux there
// has no such session, and unread when the host could not be reached.
func (l *Launcher) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	host, err := l.hostOf(h)
	if err != nil {
		return spec.Holding{}, h, err
	}
	out, err := l.tmux(ctx, host, "list-panes", "-t", pane(h.Key), "-F", "#{pane_dead} #{pane_dead_status}")
	switch {
	case err == nil:
	case exitCode(err) > 0:
		return spec.Holding{Is: spec.HoldGone}, h, nil
	default:
		return spec.Holding{Is: spec.HoldUnread}, h, err
	}
	f := strings.Fields(strings.SplitN(string(out), "\n", 2)[0])
	if len(f) == 0 {
		return spec.Holding{Is: spec.HoldUnread}, h, fmt.Errorf("tmux on %s listed no pane for %s", host, h.Key)
	}
	if f[0] != "1" {
		return spec.Holding{Is: spec.HoldHeld}, h, nil
	}
	hold := spec.Holding{Is: spec.HoldGone}
	if len(f) > 1 {
		if n, err := strconv.Atoi(f[1]); err == nil {
			hold.Exit = &n
		}
	}
	return hold, h, nil
}

// Open is the line a person runs to reach h: ssh with a terminal to its host,
// and tmux attach-session there. It runs nothing, and is false for another
// launcher's handle or one with no key or host.
func (l *Launcher) Open(h spec.Handle) (spec.Command, bool) {
	if h.Launcher != l.Name() || h.Key == "" {
		return spec.Command{}, false
	}
	host, err := l.hostOf(h)
	if err != nil {
		return spec.Command{}, false
	}
	return spec.Command{Argv: []string{sshProgram, "-t", "--", host, Line([]string{"tmux", "attach-session", "-t", exact(h.Key)})}}, true
}

// exitCode is the status the remote command exited with, -1 when err is not
// an exit: an unreachable host, a timeout, no ssh.
func exitCode(err error) int {
	if ee, ok := errors.AsType[*ExitError](err); ok {
		return ee.Status
	}
	return -1
}
