package orca

// Orca's answers, read. Every call names this machine's own Orca, so an
// Orca the environment or a pairing points at elsewhere is never asked.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The codes of Orca's errors this launcher tells apart; any other is unread.
const (
	codeStale    = "terminal_handle_stale"
	codeNoFolder = "selector_not_found"
	codeDown     = "runtime_unavailable"
)

// An Error is a call Orca answered with an error of its own.
type Error struct{ Call, Code, Message string }

// Is makes a call that found no Orca answer to spec.ErrOrcaDown.
func (e *Error) Is(target error) bool { return target == spec.ErrOrcaDown && e.Code == codeDown }

func (e *Error) Error() string {
	if e.Code == codeDown {
		return "Orca is not running, or does not answer: start it, skein never does"
	}
	return fmt.Sprintf("orca %s: %s (%s)", e.Call, e.Message, e.Code)
}

// is whether err is Orca's own error code.
func is(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// ask runs one orca command and reads its result into v. An answer that is
// not Orca's JSON is an error, never an empty result.
func (l *Launcher) ask(ctx context.Context, v any, sub ...string) error {
	name := sub[0] + " " + sub[1]
	out, err := l.Run(ctx, slices.Concat([]string{program}, sub, []string{"--environment", "local", "--json"}))
	var a struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	bad := json.Unmarshal(out, &a)
	switch {
	case bad == nil && a.Error != nil:
		return &Error{Call: name, Code: a.Error.Code, Message: a.Error.Message}
	case err != nil:
		return err
	case bad != nil:
		return fmt.Errorf("reading orca %s's answer: %w", name, bad)
	case !a.OK || a.Result == nil:
		return fmt.Errorf("orca %s answered with no result and no error", name)
	}
	if err := json.Unmarshal(a.Result, v); err != nil {
		return fmt.Errorf("reading orca %s's answer: %w", name, err)
	}
	return nil
}

// A terminal is one of Orca's, as create, list and show print it. PID is
// create's alone: the shell it runs as. Its title is Orca's to change, so it
// is shown to a person and never says whose the terminal is.
type terminal struct {
	Handle      string `json:"handle"`
	Incarnation string `json:"incarnationId"`
	Title       string `json:"title"`
	Connected   bool   `json:"connected"`
	PID         int    `json:"processId"`
	Tab         string `json:"tabId"`
	Leaf        string `json:"leafId"`
	Printed     *int64 `json:"lastOutputAt"` // in ms, nil where Orca says none
	PaneKey     string `json:"paneKey"`      // create's alone, for the two above
	Verdict     string `json:"verdict"`      // the terminal host's on it, as list gives it
}

// pane is t's tab and leaf as one key, "" where Orca named no tab.
func (t terminal) pane() string {
	if t.PaneKey != "" || t.Tab == "" || t.Leaf == "" {
		return t.PaneKey
	}
	return t.Tab + ":" + t.Leaf
}

// show is the terminal handle names.
func (l *Launcher) show(ctx context.Context, handle string) (terminal, error) {
	var r struct {
		Terminal *terminal `json:"terminal"`
	}
	err := l.ask(ctx, &r, "terminal", "show", "--terminal", handle)
	if err == nil && (r.Terminal == nil || r.Terminal.Handle != handle) {
		err = fmt.Errorf("orca terminal show answered for another terminal than %s", handle)
	}
	if err != nil {
		return terminal{}, err
	}
	return *r.Terminal, nil
}

// terminals is every live terminal of this Orca. A list Orca cut short is an
// error: what it left out would read as gone.
func (l *Launcher) terminals(ctx context.Context) ([]terminal, error) {
	var r struct {
		Terminals *[]terminal `json:"terminals"`
		Truncated bool        `json:"truncated"`
	}
	if err := l.ask(ctx, &r, "terminal", "list", "--limit", "10000"); err != nil {
		return nil, err
	}
	switch {
	case r.Terminals == nil:
		return nil, errors.New("orca terminal list answered with no list")
	case r.Truncated:
		return nil, errors.New("orca terminal list was cut short, so which terminals it holds is unread")
	}
	return *r.Terminals, nil
}

// The verdicts of Orca's terminal host a start goes on with. One that exited
// is started by Orca with the next terminal.
const (
	hostLive   = "live"
	hostExited = "exited"
)

// host is the pid of the process that holds Orca's terminals and outlives
// Orca, 0 where it has exited. A host in any other state is an error: a
// terminal made then may not be kept.
func (l *Launcher) host(ctx context.Context) (int, error) {
	var r struct {
		Daemon struct {
			Verdict string `json:"verdict"`
			PID     int    `json:"pid"`
			Detail  string `json:"detail"`
		} `json:"daemon"`
	}
	if err := l.ask(ctx, &r, "terminal-daemon", "status"); err != nil {
		return 0, err
	}
	switch d := r.Daemon; {
	case d.Verdict == hostLive && d.PID > 0:
		return d.PID, nil
	case d.Verdict == hostExited:
		return 0, nil
	default:
		return 0, fmt.Errorf("orca's terminal host is %q (%s), so a terminal made now may not outlive Orca: see orca terminal-daemon status", d.Verdict, d.Detail)
	}
}

// exit is the status the program of an ended terminal exited with, nil where
// Orca did not keep it.
func (l *Launcher) exit(ctx context.Context, handle string) *int {
	var r struct {
		Wait struct {
			Satisfied bool `json:"satisfied"`
			ExitCode  *int `json:"exitCode"`
		} `json:"wait"`
	}
	if err := l.ask(ctx, &r, "terminal", "wait", "--terminal", handle, "--for", "exit", "--timeout-ms", "1000"); err != nil || !r.Wait.Satisfied {
		return nil
	}
	return r.Wait.ExitCode
}
