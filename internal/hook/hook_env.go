package hook

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/phase"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/registry"
)

// Env is app/hooks's: the session's identity.
type Env = hooks.Env

// Project is app/hooks's.
type Project = hooks.Project

// Watcher is app/hooks's.
type Watcher = hooks.Watcher

// Acker is app/hooks's.
type Acker = hooks.Acker

// EnvContract and EnvRun are the variables a launch carries skein's
// contract version and its run id in.
const (
	EnvContract = hooks.EnvContract
	EnvRun      = hooks.EnvRun
)

// EnvFrom reads Env through get, os.Getenv in the binary.
func EnvFrom(get func(string) string) Env { return hooks.EnvFrom(get) }

// Deps are app/hooks's stores and the process's streams: the edge adds In,
// Out and Err, and the runtime's reader of the payload on In.
type Deps struct {
	hooks.Deps
	In io.Reader
	// Read turns the runtime's payload on In into skein's Event: the
	// runtime's own ParseEvent, bounded, which the binary hands in so that
	// nothing here names a runtime's JSON. nil reads nothing.
	Read func(io.Reader) (spec.Event, error)
	// Encode writes skein's answer in the runtime's own shape for an event,
	// and EncodeDeny a PreToolUse refusal with the exit status it owes: the
	// runtime's own, which the binary hands in beside Read. nil says
	// nothing, and a deny with no writer exits 2.
	Encode     func(event string, r spec.Reply, w io.Writer) error
	EncodeDeny func(r spec.Reply, out, errw io.Writer) int
	// Says is the runtime's words for a stand-down, which Told hands in.
	Says spec.StandDownSayer
	// Wait is the Stop's wait's clock, zero in the binary.
	Wait WaitClock
	// Screen reads the machine's screen for the GUI guard (#3592); nil
	// reads nothing, which the guard lets through.
	Screen spec.ScreenReader
	// Engine is asked first, and its answer is the hook's; nil asks none.
	Engine   spec.EngineHook
	Out, Err io.Writer
}

// readEvent is the payload as an Event; a hook handed no reader reads
// nothing, which every entry treats as an unreadable payload.
func (d Deps) readEvent() (spec.Event, error) {
	if d.Read == nil {
		return spec.Event{Background: -1}, errors.New("no reader for the runtime's payload")
	}
	return d.Read(d.In)
}

// ReadEvent is the runtime's reader of its hook payload, set by the binary
// that wires the runtime (X-193); Machine hands it to every hook it runs.
var ReadEvent func(io.Reader) (spec.Event, error)

// Encode and EncodeDeny are the runtime's writers of a hook's answer, set
// by the binary beside ReadEvent; Machine hands them to every hook it runs.
var (
	Encode     func(event string, r spec.Reply, w io.Writer) error
	EncodeDeny func(r spec.Reply, out, errw io.Writer) int
)

// ReadScreen is the OS reader's screen, for the GUI guard (#3592), set by the
// binary that wires the machine adapter; Machine hands it to every hook it
// runs, and nil reads nothing, which the guard lets through.
var ReadScreen spec.ScreenReader //nolint:gochecknoglobals // the seam the binary wires, as UserLookup is: hook may not import the adapter

// reply writes r as the answer to event; an error is for the caller to
// weigh, a hook that only informs failing open.
func (d Deps) reply(event string, r spec.Reply) error {
	if d.Encode == nil {
		return errors.New("no writer for the runtime's answers")
	}
	return d.Encode(event, r, d.Out)
}

// denyWith refuses a tool call with reason and returns the exit status:
// 0 once the refusal is written, 2 when it cannot be, which the runtime reads as
// a deny too.
func (d Deps) denyWith(reason string) int {
	return DenyTo(d.EncodeDeny, d.Out, d.Err, reason)
}

// DenyTo is denyWith for a caller with no Deps: write is the runtime's
// EncodeDeny, nil for none.
func DenyTo(write func(r spec.Reply, out, errw io.Writer) int, out, errw io.Writer, reason string) int {
	if write == nil {
		_, _ = io.WriteString(errw, reason) //nolint:errcheck // exit 2 is the deny
		return 2
	}
	return write(spec.Reply{Deny: reason}, out, errw)
}

// watchers are the files a session is woken by, under skein's folders dirs,
// the stand-down told in says and each telling recorded by told.
func watchers(dirs paths.Dirs, says spec.StandDownSayer, told func(spec.Event, map[string]any)) []Watcher {
	return []Watcher{&Inbox{Dirs: dirs}, StandDown{Dirs: dirs, Says: says, Told: told}}
}

// Told is d with the runtime it runs under handed in, by the words it tells
// a session to stand down with: its Stop's block and its watcher's wake.
// The hook names no runtime.
func (d Deps) Told(says spec.StandDownSayer) Deps {
	rec := d
	d.Says, d.Watchers = says, watchers(d.Dirs, says, func(in spec.Event, data map[string]any) { rec.record(in, spool.GuardDecision, data) })
	return d
}

// Machine is the binary's Deps, over d, skein's folders as the run read
// them once at its start (#3455).
func Machine(d paths.Dirs) Deps {
	return Deps{
		Dirs: d,
		Read: ReadEvent, Encode: Encode, EncodeDeny: EncodeDeny,
		In: os.Stdin, Out: os.Stdout, Err: os.Stderr, Env: EnvFrom(os.Getenv), Now: time.Now, Ctx: context.Background(),
		Ticket: func(ctx context.Context, ticket string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			return tickets.Reader().State(ctx, ticket)
		},
		Load:   func(name string) (*Project, error) { return LoadProject(d, name) },
		Screen: ReadScreen,
		Sends:  hooks.SendsUnder(d),
		Engine: engineOf(d),
		PushedRoster: func(ctx context.Context, project, dir, src string, commits bool) (bool, error) {
			return pushedRoster(ctx, d, project, dir, src, commits)
		},
		Redaction: hooks.RedactionOf,
		Phase:     func(f *formation.Formation) (phase.Source, error) { return phase.SourceOf(d, f) },
		Runs:      runlog.SourceWith(d, gitread.DefaultBranch{}),
		Proofs:    proofsOf,
		Outgoing:  gitread.Outgoing, Remote: gitread.Remote, Default: gitread.DefaultName, Recent: gitread.Recent, Changed: gitread.Changed,
		Branch: func(ctx context.Context, dir string) string {
			ctx, cancel := context.WithTimeout(ctx, gitread.Quick)
			defer cancel()
			s, err := gitread.Read(ctx, dir)
			if err != nil {
				return ""
			}
			return s.Branch
		},
		Watchers: watchers(d, nil, nil), // Told gives them the stand-down's words
		Record:   spool.Append,
		Bind:     bound.Write,
		Bound:    bound.Read,
		Jobs:     MachineJobs(d),
		Awake:    func(pid int) string { return proc.HoldAwake(d, pid) },
		Holds: func(project string) (map[string]plan.Stop, error) {
			if d.State == "" {
				return nil, errNoState
			}
			return plan.ReadStopped(filepath.Join(d.State, project, "stopped.json"))
		},
	}
}

// errNoState is a Dirs with no state folder: the home and XDG_STATE_HOME
// were not read.
var errNoState = errors.New("skein's state folder is not known")

// LoadProject is the registry's project, every config file read, from d's
// folders.
func LoadProject(d paths.Dirs, name string) (*Project, error) {
	e, ok, err := registry.Lookup(d, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%s is not in the registry", name)
	}
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return nil, err
	}
	t, err := config.Load(config.Paths{Roster: e.File, Machine: mf, Dirs: d})
	if err != nil {
		return nil, err
	}
	if t.Formation.Project != name {
		return nil, fmt.Errorf("the registry's file for %s holds project %s", name, t.Formation.Project)
	}
	gitread.SetFetchTimeout(t.Machine.Git.FetchTimeoutDur())
	return &Project{Tree: t}, nil
}

// failed is the exit of a hook that panicked: a recording entry notes
// guard.unread with what happened, clipped and redacted, and exits 0, since
// exit 2 from it would wake the agent with a stack trace; a closed guard
// refuses with the same deny it gives for anything it cannot read.
func failed(p any, event, guard string, in spec.Event, d Deps) int {
	what := redact.Shapes().String(clip(fmt.Sprint(p), HeadLen))
	if guard != "" {
		return refuse(d, "skein: the guard failed: "+what)
	}
	d.record(in, spool.GuardUnread, map[string]any{keyReason: "the hook failed: " + what, "event": event})
	return 0
}

// proofsOf reads the proofs in the run logs open hands back, for the
// guards in app/hooks, which import no fact store.
func proofsOf(ctx context.Context, f *formation.Formation, since time.Time, open func(*formation.Formation, formation.Runs) (spec.RunSource, error)) (func(string) bool, []string) {
	proof, errs := runlog.Proofs(ctx, f, since, open)
	return func(tree string) bool { _, ok := proof(tree); return ok }, errs
}
