// Package hookrun runs a team hook: the program a team names in a
// roster's [[hook]], handed the event as JSON on its stdin, in the agent's
// worktree, with a bare environment and the hook's timeout. go-proc's Run
// holds the bounds: the deadline, the output cap, and the stop of the whole
// tree, so a hook that hangs or forks leaves no process behind. What is ours
// is the event, the folder, and the table from how the hook ended to allow,
// deny or unread.
package hookrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/runcost"
)

// MaxOutput is how many bytes of each of a hook's streams are kept; a hook
// that writes more is ended, and its result is unread.
const MaxOutput = 64 << 10

// A Hook is a team hook's command and its bounds.
type Hook struct {
	// Name is the hook's name in the roster, for its causes.
	Name string
	// Path is the program: an absolute path, never a name looked up.
	Path string
	// Args are its arguments, each one argument; no shell reads them.
	Args []string
	// Env is NAME=value pairs given beside go-proc's bare environment
	// (PATH, LANG and the home names); nothing else of skein's reaches it.
	Env []string
	// Timeout is how long the hook may run, more than zero.
	Timeout time.Duration
}

// Outcome is what a hook's run says of the action it was asked about.
type Outcome string

// The outcomes, a closed list.
const (
	// Allow is the hook's exit 0.
	Allow Outcome = "allow"
	// Deny is its exit 2, with its stdout as the reason.
	Deny Outcome = "deny"
	// Unread is every other end: another exit, a timeout, a missing
	// program, output past MaxOutput, or a run refused. The guard reads it
	// as unread (R9), never as allow.
	Unread Outcome = "unread"
)

// A Result is a hook's outcome and its reason: the hook's stdout for a
// deny, the cause for an unread, empty for an allow.
type Result struct {
	Outcome Outcome
	Reason  string
}

// Run runs h in dir with event on its stdin.
func Run(ctx context.Context, h Hook, dir string, event []byte) Result {
	runcost.Started(runcost.Name(h.Path)) // the program alone: its arguments are the roster's
	defer runcost.Trace("hook " + filepath.Base(h.Path))()
	res, err := proc.Run(ctx, proc.Cmd{
		Path:      h.Path,
		Args:      h.Args,
		Dir:       dir,
		Env:       append(proc.Bare(), h.Env...),
		Stdin:     bytes.NewReader(event),
		Timeout:   h.Timeout,
		MaxOutput: MaxOutput,
	})
	return judge(h, res, err)
}

// judge is the table from how a run ended to its outcome.
func judge(h Hook, res proc.Result, err error) Result {
	var ended proc.Ended
	switch {
	case errors.As(err, &ended):
		return unread(h, ended.Error())
	case err != nil:
		return unread(h, err.Error())
	case res.End != proc.EndExited:
		return unread(h, fmt.Sprintf("it ended by %s", res.End))
	case res.Code == 0:
		return Result{Outcome: Allow}
	case res.Code == 2:
		return Result{Outcome: Deny, Reason: strings.TrimSpace(string(res.Stdout))}
	}
	return unread(h, fmt.Sprintf("it exited %d", res.Code))
}

// unread is h's run as unread, naming the hook and why.
func unread(h Hook, why string) Result {
	return Result{Outcome: Unread, Reason: fmt.Sprintf("hook %s: %s", h.Name, why)}
}
