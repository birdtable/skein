// Package hooks holds what a hook knows beyond its payload: the session's
// identity (Env) and the stores it reads (Deps), with no stream in them.
// A hook takes an event and a Deps in and gives a reply out; the streams and
// the exit code are the edge's (internal/hook).
package hooks

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A Project is one project's config as a hook reads it.
type Project struct {
	Tree *roster.Tree
}

// A Watcher is a file skein delivers through: the brief names its path in
// watchPaths, and FileChanged on that path asks it what to say. The inbox is the first; the stand-down request (standdown.go) is
// the second.
type Watcher interface {
	Name() string
	Path(project, agent string) (string, error)
	// Wake is what to tell the session, "" for nothing: the hook exits 2
	// with it on stderr, which wakes the runtime.
	Wake(e Env, in spec.Event) (string, error)
}

// An Acker is a Watcher whose delivery is confirmed: Ack is called once the
// wake is written to stderr, never before, so a hook cut off between the
// read and the wake leaves what it read to be told again.
type Acker interface {
	Ack(e Env) error
}

// Deps are the stores a hook reads beyond its payload, each a seam a test
// fills (docs/extending.md). The process's streams and the runtime's payload
// reader are the edge's (internal/hook), not here.
type Deps struct {
	Env Env
	// Dirs is skein's folders, read once where the hook run starts and
	// handed down.
	Dirs paths.Dirs
	// Runtime is the runtime word on the hook line, which a line records.
	Runtime string
	Now     func() time.Time
	Ctx     context.Context
	// Sends counts an agent's messages for the rate guard; nil counts none,
	// which the guard lets through and records.
	Sends spec.SendLog
	// Load is the project's config tree.
	Load func(project string) (*Project, error)
	// Redaction is what f's roster clears from a tool's output (RedactionOf):
	// nil clears nothing, and an error leaves the output as the tool gave it.
	Redaction func(f *formation.Formation) (Redaction, error)
	// PushedRoster is whether dir is a clone of the repo holding project's
	// roster, and then why the roster at src does not load; commits is that
	// the line commits before it pushes. A read that gave no answer is
	// ErrRosterUnread, which the gate refuses (R9).
	PushedRoster func(ctx context.Context, project, dir, src string, commits bool) (bool, error)
	// Phase is the project's phase file, and Runs the run logs at r, the
	// agent's team's or the project's (formation.RunsFor).
	Phase func(f *formation.Formation) (observe.PhaseSource, error)
	Runs  func(f *formation.Formation, r formation.Runs) (spec.RunSource, error)
	// Proofs reads the run logs Runs opens since once and answers whether a tree has an
	// e2e verdict that proved it; errs are the places it could not read.
	Proofs func(ctx context.Context, f *formation.Formation, since time.Time, runs func(*formation.Formation, formation.Runs) (spec.RunSource, error)) (proven func(tree string) bool, errs []string)
	// Outgoing are the paths a push from dir carries; Remote is dir's
	// origin as owner/name; Branch is dir's branch.
	Outgoing func(ctx context.Context, dir string) ([]string, error)
	Remote   func(ctx context.Context, dir string) (string, error)
	Branch   func(ctx context.Context, dir string) string
	// SameFolder is whether two paths are one folder, as the disk holds them;
	// a path beside itself is whether it can be read. nil says neither.
	SameFolder spec.SameFolder
	// Default is the name of dir's default branch; Recent are the first-parent
	// commits back from a ref, with their trees.
	Default func(ctx context.Context, dir string) (string, error)
	Recent  func(ctx context.Context, dir, ref string, n int) ([]spec.Commit, error)
	// Changed are the paths a push of src to the default branch lands: src
	// past the default branch, not dir's own upstream.
	Changed  func(ctx context.Context, dir, src string) ([]string, error)
	Watchers []Watcher
	// Record appends to the spool under d, the run's Dirs.
	Record func(d paths.Dirs, e event.Event) error
	// RecordEnd keeps the end of a turn whose ask got no answer, one file a
	// session; nil keeps it as Record does.
	RecordEnd func(d paths.Dirs, e event.Event) error
	// Bind writes the binding, and Bound reads the one there.
	Bind  func(d paths.Dirs, b bound.Binding) error
	Bound func(d paths.Dirs, project, agent string) (bound.Binding, error)
	// Jobs is the heavy-job slot's answer for a Bash command: a deny that
	// names the wrapper, or nothing. It fails open.
	Jobs func(command string) ([]byte, bool)
	// Holds is the project's stop holds (the fleet's holds table): who a person
	// stopped and who sleeps.
	Holds func(ctx context.Context, project string) (map[string]plan.Stop, error)
	// Ticket is a ticket's state as one comparable word, for the note a held
	// message becomes: nil, or an error, leaves it unread, and the
	// note is held all the same.
	Ticket func(ctx context.Context, ticket string) (string, error)
	// Awake keeps the machine from idle sleep while the session's process
	// pid runs, when machine.toml's hold_awake asks it to, and says what it
	// did. nil holds nothing.
	Awake func(pid int) string
	// Brief is the brief a session start hands agent of project p: Brief
	// below, with the edge's reads (internal/hook). nil briefs nothing.
	Brief func(ctx context.Context, p *Project, agent string) string
	// ReadFile is an instruction file's or a role card's text, for the
	// brief; nil reads none, and the brief says each could not be read.
	ReadFile func(path string) ([]byte, error)
	// RunLog is what the brief says of agent's run log in team's logs at r,
	// read from the default branch; nil reads none.
	RunLog func(ctx context.Context, f *formation.Formation, r formation.Runs, team, agent string) RunLog
	// FetchFailed is the brief's line for a clone whose last fetch failed,
	// and whether it failed; nil says none did.
	FetchFailed func(clone string) (string, bool)
	// PIDStart is when a pid started, as the process table reads it, and
	// Alive whether a pid that started then still runs (spec.Liveness):
	// a start's binding names its process by both (B-461).
	PIDStart func(pid int) (string, error)
	Alive    spec.Liveness
	// Shim puts the forge program's shim in dir (spec.ForgeCLI's Link), so
	// a session start can put dir first on the session's PATH. nil
	// puts none there.
	Shim func(dir string) error
}

// errNoLoad is a hook handed no reader of the project's config.
var errNoLoad = errors.New("no reader of the fleet's config")

// errNoSends is a hook handed no count of the messages sent.
var errNoSends = errors.New("no count of the messages sent")

// ErrRosterUnread is a push whose repo could not be read in time to say
// whether it holds the fleet's roster: the gate refuses it, as a gate that
// can't run does (R9), where a read that answered "another repo" passes.
var ErrRosterUnread = errors.New("whether this push carries the fleet's roster was not read")
