package spec

import (
	"errors"
	"time"
)

// The binding: which session an agent is, written by the SessionStart hook
// into skein's own state folder, never into the worktree, and read by the
// facts that keep the file, the domain's rules and the surfaces (#1103). It
// is the one way to find an agent that works for every launcher.

// A Binding is which session an agent is: a row of its fleet's bindings.
type Binding struct {
	Schema     int    `json:"schema"`
	Project    string `json:"project"`
	Agent      string `json:"agent"`
	SessionID  string `json:"sessionId"`
	Transcript string `json:"transcript,omitempty"`
	Cwd        string `json:"cwd,omitempty"`
	// PID is $CLAUDE_PID, which Claude Code exports to every hook command,
	// and nil when it was not set: unread, never 0.
	PID *int `json:"pid"`
	// PIDStart is when PID started, as proc reads it, so a pid taken by
	// another process later is not read as the session.
	PIDStart string `json:"pidStart,omitempty"`
	// Source is SessionStart's: startup, resume, clear, compact or fork. A
	// /clear mints a new session id, and the binding follows it.
	Source string `json:"source,omitempty"`
	// Config is the hash of the effective config the session was started
	// with, SKEIN_CONFIG from the launch, "" when the
	// launch passed none: unread, never current.
	Config string `json:"config,omitempty"`
	// Home is the label of the config home the session runs in, SKEIN_HOME
	// from the launch. It is what a change of licence is
	// read against. "" is unread (a schema 1 binding, or a launch that said
	// nothing), never the default home.
	Home string `json:"home,omitempty"`
	// Account is the label of the account the home ran on at the start,
	// SKEIN_ACCOUNT: on a home the switcher rewrites, whichever account was
	// active. A start in the same home on another account takes
	// account_dialog's rule, since the runtime asks before it resumes a session
	// another account wrote.
	Account string `json:"account,omitempty"`
	// AccountBy is who chose the home: AccountByCommand for a command's
	// override, AccountByRoster for the roster's own value, "" unread.
	AccountBy string `json:"account_by,omitempty"`
	// RunID is the run the session belongs to, SKEIN_RUN from the launch,
	// which the hook, the stop and the park, each in a process of its own,
	// read back here. "" is unread: an older binding, or a launch that
	// passed none, and never a made-up id.
	RunID string    `json:"runId,omitempty"`
	At    time.Time `json:"at"`
	// Step is the session's count of turns so far, and InTurn whether the
	// last one is still open: the hook mints a step id from them on a
	// prompt and stamps it on every event until the turn's Stop. Both
	// are absent from an older binding, which counts
	// from none.
	Step   int  `json:"step,omitempty"`
	InTurn bool `json:"inTurn,omitempty"`
}

// Who chose a session's home (Binding.AccountBy, SKEIN_ACCOUNT_BY): a
// command's override, or the roster's own value.
const (
	AccountByCommand = "command"
	AccountByRoster  = "roster"
)

// ErrNoBinding is an agent whose binding is not there: read, and empty. The
// file's reader and the domain both name it, so one test of it holds for
// either.
var ErrNoBinding = errors.New("no binding")
