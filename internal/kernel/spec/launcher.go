package spec

// The launcher's slot: the interface
// every launcher implements, the values that cross it, and the helpers
// every launcher shares.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	ws "github.com/birdtable/skein/internal/kernel/workspace"
)

// LauncherCaps is what a launcher can do. The planner asks before it promises.
type LauncherCaps struct {
	Argv         bool // hosts any command line: tmux, and Superset through --command
	Send         bool // can type into a session
	NativeResume bool // owns resume itself: the claude launcher
	Labels       bool // stamps an ownership label and lists by it
	Survives     bool // comes back after a reboot without launchd or systemd
	// Workspace makes the agent's folder itself (WorkspaceProvider): Superset's
	// worktree workspace. Without it skein adds a git worktree.
	Workspace bool
	// Remote is a session that runs on another machine: nothing of it is on
	// this disk, so the launcher is the source for what it does.
	Remote bool
	// NoAccount is a launcher that cannot carry the account a start runs
	// on (CLAUDE_CONFIG_DIR and the SKEIN_ variables of the binding): a
	// start on a home other than the default is refused there.
	NoAccount bool
	// Kept is what the launcher keeps of a session whose process ended, in
	// its own words: tmux's "pane", Superset's "terminal". "" is "session".
	// A plan's restart names it (G-353): it read tmux's whatever kept it.
	Kept string
}

// KeptWord is what c's launcher keeps of a session whose process ended:
// its own word, or "session".
func (c LauncherCaps) KeptWord() string {
	if c.Kept == "" {
		return "session"
	}
	return c.Kept
}

// HandleVersion is the shape of Handle this build writes. A handle of
// another version is read by the launcher that wrote it, or refused.
const HandleVersion = 1

// A Handle is a launcher's own record of a session, opaque to everything
// else: what is in State is the launcher's. Claude's session id is not here
// but in the agent's binding, so the two never tangle again.
type Handle struct {
	Launcher string          `json:"launcher"`
	Agent    string          `json:"agent"`
	Key      string          `json:"key"` // durable: tmux session, Superset workspace
	State    json.RawMessage `json:"state,omitempty"`
	Version  int             `json:"version"`
}

// Hold is whether the launcher still holds a session.
type Hold int

// The three answers, each named for Hold: the bare Held is the Locker's
// lock (machine.go). HoldUnread is never read as HoldGone. (Unread is Tri's.)
const (
	HoldUnread Hold = iota
	HoldGone
	HoldHeld
)

// Holding is whether the launcher still holds a session, and how its process
// ended where the launcher kept that. Never whether the agent is busy: that
// is the runtime's own to say.
type Holding struct {
	Is   Hold
	Exit *int
}

// Launcher is the interface every launcher fills. Opener, Closer and Outsider are
// its roles, each in a file of its own; Opener and Closer are empty until the
// moves fill them, and Outsider lists what skein did not start.
type Launcher interface {
	Opener
	Closer
	Outsider
	// Name is the value of skein.toml's launcher that picks this one.
	Name() string
	Capabilities() LauncherCaps
	// Start hosts c for agent and returns its handle, labelled for project.
	// A handle with a Key beside an error is a session that runs, or may,
	// though its start did not finish: the caller keeps a record of it.
	Start(ctx context.Context, project, agent string, c Command) (Handle, error)
	// Resume hosts c again in h. ErrNotSupported without NativeResume.
	Resume(ctx context.Context, h Handle, c Command) (Handle, error)
	// Close ends h, waiting up to grace. Closing a closed session is not an
	// error. Whether it is safe to close is the caller's, never this: an
	// agent stops only after it stands down.
	Close(ctx context.Context, h Handle, grace time.Duration) error
	// Send types text into h. ErrNotSupported without Send.
	Send(ctx context.Context, h Handle, text string) error
	// List is every session this launcher holds for project, by its label,
	// never by a name prefix.
	List(ctx context.Context, project string) ([]Handle, error)
	// State is whether h is still held, with h as the launcher reads it now:
	// a short-lived id read again.
	State(ctx context.Context, h Handle) (Holding, Handle, error)
}

// A Router is a launcher made of launchers: one project's, when its agents
// do not all run on one, as app/lifecycle's Mux is. For is the
// launcher agent runs on, and Each every launcher in use, by name.
type Router interface {
	Launcher
	For(agent string) (Launcher, error)
	Each() []Launcher
}

// A Labelled is one session a launcher holds, with the project its label
// names.
type Labelled struct {
	Project string
	Handle  Handle
}

// An AllLister is a launcher that can list every project's sessions at
// once, which the machine cap counts. A launcher without
// it leaves the machine count unread for its projects.
type AllLister interface {
	ListAll(ctx context.Context) ([]Labelled, error)
}

// A Retirer is a launcher with something to clear away once an agent has
// stood down clean and pushed and been closed: Superset's workspace. It
// refuses a handle whose Settled says otherwise. Only a stop's
// close calls it, with the stand-down's reading as the proof, never a restart's, so a
// crashed session resumes where it ran.
type Retirer interface {
	Retire(ctx context.Context, project string, h Handle, s Settled) error
}

// An Orphan is something a launcher made for one of a project's agents
// that the roster no longer declares: Superset's workspace of a removed
// agent. Kept is why skein leaves it for a person, "" for one it
// archives.
type Orphan struct {
	Launcher string
	// Agent is who it was made for, "" when skein has no record of making
	// it.
	Agent string
	Key   string
	Name  string
	Kept  string
	// Live is a Kept for a terminal still running in it, which a stop that
	// stands the agent down closes first.
	Live bool
}

// An Orphaner is a launcher whose leftovers can be named and cleared away.
// Orphans reads what it made for project whose agent declared
// says is gone; ArchiveOrphan clears one, reading it again first, and
// refuses one that is Kept, or is no longer an orphan, with ErrKept.
type Orphaner interface {
	Orphans(ctx context.Context, project string, declared func(agent string) bool) ([]Orphan, error)
	ArchiveOrphan(ctx context.Context, project string, o Orphan) error
}

// A Move is an agent whose workspace stands in another layout than its
// config now gives it: From is the one it has, To the one it is to
// have. Live is a terminal still running in it: it moves at its next start.
type Move struct {
	Launcher string
	Agent    string
	From, To string
	Key      string
	Name     string
	// Live is a move that waits for the agent's next start, and Held which
	// source held it: Superset's terminal list, skein's own reading of the
	// agent's session, or a reading that could not be made.
	Live bool
	Held string
}

// A Mover is a launcher whose agents' workspaces can change layout.
// Moves reads which of agents stand in another layout than their
// config's; Move archives one's old workspace, reading it again first, so
// its next start makes the new one, and refuses a live one with ErrKept.
type Mover interface {
	Moves(ctx context.Context, project string, agents []string) ([]Move, error)
	Move(ctx context.Context, project string, m Move) error
}

// A LayoutUse is one layout a project's agents have, who has it, and what
// it costs the launcher's host, in words.
type LayoutUse struct {
	Launcher string
	Layout   string
	Agents   []string
	Cost     string
}

// A LayoutReporter is a launcher whose workspaces have layouts: Layouts is
// agents grouped by the layout each is to have, in the order of agents.
type LayoutReporter interface {
	Layouts(agents []string) ([]LayoutUse, error)
}

// An UnseenRecord is a record of a workspace a launcher made that its last
// listing did not hold, since Since: kept until the agent's next
// stop or start finds the workspace gone.
type UnseenRecord struct {
	Launcher string
	Agent    string
	Key      string
	Name     string
	Since    time.Time
	// Path is the record's file, for a person to clear one nothing will.
	Path string
}

// An Unseer is a launcher that keeps records of what it made, and can say
// which a listing did not hold.
type Unseer interface {
	Unseen(project string) ([]UnseenRecord, error)
}

// ErrKept is an orphan archive refused: what it would clear is in use, or
// not skein's to clear.
var ErrKept = errors.New("left for a person")

// Settled is the caller's reading of an agent's folder and its stand-down,
// the proof a Retire needs: no file changed, no commit unpushed, and the
// stand-down logged. Dirty or Unpushed nil is a reading not taken, which
// is not settled: what could not be read never reads as clean.
type Settled struct {
	Agent     string
	Dirty     *int
	Unpushed  *int
	StoodDown bool
}

// ErrNotSettled is a Retire refused for want of its proof.
var ErrNotSettled = errors.New("not settled")

// Check is nil for a settled agent, else ErrNotSettled with what is not:
// "builder-2 is dirty (3 files) and 2 commits unpushed: not retired".
func (s Settled) Check() error {
	var why []string
	switch {
	case s.Dirty == nil:
		why = append(why, "unread (its changes)")
	case *s.Dirty > 0:
		why = append(why, fmt.Sprintf("dirty (%d %s)", *s.Dirty, noun(*s.Dirty, "file")))
	}
	switch {
	case s.Unpushed == nil:
		why = append(why, "unread (what is unpushed)")
	case *s.Unpushed > 0:
		why = append(why, fmt.Sprintf("%d %s unpushed", *s.Unpushed, noun(*s.Unpushed, "commit")))
	}
	if !s.StoodDown {
		why = append(why, "not stood down")
	}
	if len(why) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s is %s: not retired", ErrNotSettled, s.Agent, strings.Join(why, " and "))
}

// noun is one's word for n of them. The kernel imports nothing outside
// itself and the standard library, so not go-humanize.
func noun(n int, one string) string {
	if n == 1 {
		return one
	}
	return one + "s"
}

// A WorkspaceProvider is a launcher with LauncherCaps.Workspace: it makes
// the agent's folder as its own workspace. Provide
// returns the folder, making it when absent, and is idempotent: a second
// call with the same Workspace returns the same folder, Made false. A
// launcher without the capability answers ErrNotSupported, and skein adds a
// git worktree.
type WorkspaceProvider interface {
	Provide(ctx context.Context, w ws.Workspace) (ws.Provided, error)
}

// ErrNotSupported is a call a launcher's caps say it cannot make.
var ErrNotSupported = errors.New("this launcher cannot do that")

// A call whose commands are known but whose answer skein does not read
// is ErrNotBuilt, forge.go's: one error for a question skein does not
// answer, whichever port asks it.

// A Runner runs one command and returns what it printed on stdout. Every
// launcher runs every command through one, so a test can record them and a
// dry run can refuse them.
type Runner func(ctx context.Context, argv []string) ([]byte, error)

// ErrNotRun is a command a launcher did not run.
var ErrNotRun = errors.New("not run")

// A Refusal is a command Refuse turned away: what would have run.
type Refusal struct{ Argv []string }

func (r *Refusal) Error() string {
	return fmt.Sprintf("the launchers are not built, so this was not run: %q", r.Argv)
}

func (r *Refusal) Unwrap() error { return ErrNotRun }

// Refuse is the Runner of this build: it runs nothing and says what would
// have run.
func Refuse(_ context.Context, argv []string) ([]byte, error) {
	return nil, &Refusal{Argv: slices.Clone(argv)}
}

// LauncherOptions are what the launchers need beyond a Command, from the
// project's config.
type LauncherOptions struct {
	// Run runs each command. nil is Refuse.
	Run Runner
	// SupersetProject is Superset's project the workspaces are made in: its
	// id or its name, "" for the one named as skein's project is.
	SupersetProject string
	// Records is skein's state folder, where a launcher keeps what it
	// made (Superset's workspaces).
	Records string
	// Folder is the folder a start of agent would run in now, from the
	// roster, "" for an agent it does not name: where Superset looks for an
	// agent started before its folder was recorded.
	Folder func(agent string) string
	// Layout is the layout of agent's Superset workspace, a word of
	// internal/kernel/layout: the agent's own, else the project's. nil is
	// clone.
	Layout func(agent string) string
	// Alive is skein's own reading of whether agent's session runs, asked
	// about the folder it ran in: runs, or what could not be read. Superset
	// holds a workspace it says runs. nil reads nothing.
	Alive func(ctx context.Context, agent, dir string) (runs bool, unread string)
}

// Runner is o's Runner, Refuse when it names none.
func (o LauncherOptions) Runner() Runner {
	if o.Run == nil {
		return Refuse
	}
	return o.Run
}

// A LauncherFactory makes one launcher from the project's options.
type LauncherFactory func(o LauncherOptions) Launcher

// SessionName is the name a launcher gives an agent's session:
// <project>_<agent>. `_` is outside the names an agent or project may take,
// so acme's web-hub and acme-web's hub never share one, and unlike
// `.` it means nothing in a tmux target.
func SessionName(project, agent string) string { return project + "_" + agent }

// NewHandle is a launcher's handle of this build's version: its name, the
// agent, the durable key and state, its own, as JSON.
func NewHandle(launcher, agent, key string, state any) Handle {
	h := Handle{Launcher: launcher, Agent: agent, Key: key, Version: HandleVersion}
	if state != nil {
		if b, err := json.Marshal(state); err == nil {
			h.State = b
		}
	}
	return h
}

// CheckHandle refuses a handle another launcher than name, or another
// version, wrote, and one with nothing recorded or no key.
func CheckHandle(name string, h Handle) error {
	switch {
	case h.Launcher == "" && h.Agent == "" && h.Key == "":
		return errors.New("no handle was recorded for the session: the launcher can close nothing without one")
	case h.Launcher != name:
		return fmt.Errorf("%s's handle for %s was given to %s", h.Launcher, h.Agent, name)
	case h.Version != HandleVersion:
		return fmt.Errorf("%s's handle for %s is version %d, and this skein reads %d", name, h.Agent, h.Version, HandleVersion)
	case h.Key == "":
		return fmt.Errorf("%s's handle for %s has no key", name, h.Agent)
	}
	return nil
}

// A Besider is a launcher that runs a command beside an agent's session h,
// in a window of the session's own that nothing waits on and no listing
// counts as a session: a repo's setup step, at the start that made the
// agent's worktree, while the agent starts at once.
type Besider interface { //nolint:iface // a launcher role: tmux and the fake fill it, and lifecycle asks it through RoleOf, outside spec
	Beside(ctx context.Context, h Handle, dir string, env map[string]string, argv []string) error
}

// A Screened launcher can read what a session's pane shows and press Enter
// in it: what a relink needs to answer the dialog its line opens. Every
// launcher that types has it, which the contract suite holds.
type Screened interface {
	// Screen is the text h's pane shows now.
	Screen(ctx context.Context, h Handle) (string, error)
	// PressEnter presses Enter in h's pane, taking what is selected.
	PressEnter(ctx context.Context, h Handle) error
}

// PressEnter presses Enter in h's pane through l, ErrNotSupported where l
// cannot.
func PressEnter(ctx context.Context, l Launcher, h Handle) error {
	s, ok := ScreenOf(l)
	if !ok {
		return ErrNotSupported
	}
	return s.PressEnter(ctx, h)
}

// ScreenOf is l as a Screened, where it can read a pane.
func ScreenOf(l Launcher) (Screened, bool) {
	s, ok := l.(Screened)
	return s, ok
}
