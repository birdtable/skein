// Package claudebg is the claude launcher: claude --bg, whose supervisor
// hosts the session as tmux does, on any system claude runs on.
// It is a launcher, so it sits with the launchers,
// and it reaches them only through kernel/spec's launcher types: it hosts
// only Claude's command line.
//
// claude keeps no label on a session, so the launcher keeps a record of
// each one it starts (records.go), and of each start before it runs
// (starting.go). A background session no record names is a person's: listed, and left alone (R2). It cannot type into a
// session, so Send is not its to do.
package claudebg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/seam"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Name is the launcher's name in skein.toml, and the program it runs.
const Name = "claude"

// Launcher is the claude launcher.
type Launcher struct {
	Run spec.Runner
	// Records is skein's state folder, where each session it started has
	// its record. Without it nothing starts and nothing is listed.
	Records string
	// Trust is the runtime's folder trust (spec.Truster), nil where the
	// runtime keeps none, and Home the label of the config home it is given
	// in. A start gives the folder its trust through them first, since a
	// background session has no pane where a person could answer the prompt.
	Trust spec.Truster
	Home  string
}

var _ spec.Launcher = (*Launcher)(nil)

// Register adds the claude launcher to r, the launchers a build knows.
func Register(r *seam.Registry[spec.LauncherFactory]) error {
	return r.Add(Name, func(o spec.LauncherOptions) spec.Launcher {
		return &Launcher{Run: o.Runner(), Records: o.Records}
	})
}

// Name is "claude".
func (*Launcher) Name() string { return Name }

// Capabilities are what claude --bg offers: it hosts only Claude's command
// line, owns its resume, cannot type, does not survive a reboot, and lists
// by skein's records. It reads claude's list in skein's own config home, so
// it carries no other account's.
func (*Launcher) Capabilities() spec.LauncherCaps {
	return spec.LauncherCaps{NativeResume: true, Labels: true, NoAccount: true}
}

// ErrNotClaude is a command line that is not Claude's: this launcher hosts
// nothing else.
var ErrNotClaude = errors.New("the claude launcher hosts only claude")

// dropped are the flags --bg does not take, each with how many words follow
// it: --bg gives the session its own id and warns of --session-id.
var dropped = map[string]int{"--session-id": 1, "--autocompact": 1}

// Argv is c as a background start, one line a person could read: claude
// --bg with the runtime's flags, less the ones --bg does not take, after
// the env words that name c's folder and environment, which Exec reads and
// a shell's env would. The prompt after -- is kept.
func Argv(c spec.Command) ([]string, error) {
	if len(c.Argv) == 0 || c.Argv[0] != Name {
		return nil, ErrNotClaude
	}
	var out []string
	if c.Dir != "" {
		out = append(out, "-C", c.Dir)
	}
	keys := make([]string, 0, len(c.Env))
	for k := range c.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !envName.MatchString(k) {
			return nil, fmt.Errorf("%q is not a variable's name", k)
		}
		out = append(out, k+"="+c.Env[k])
	}
	if len(out) > 0 {
		out = append([]string{envWord}, out...)
	}
	out = append(out, Name, "--bg")
	rest := c.Argv[1:]
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			out = append(out, rest[i:]...)
			break
		}
		if n, ok := dropped[a]; ok {
			i += n
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// flagValue is the word flag takes in argv, as "--flag value" or
// "--flag=value", before the prompt's --; "" when it is not there.
func flagValue(argv []string, flag string) string {
	for i, a := range argv {
		if a == "--" {
			break
		}
		if v, ok := strings.CutPrefix(a, flag+"="); ok {
			return v
		}
		if a == flag && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

// Start gives the folder its trust, runs the background start in c's
// folder with c's environment, and keeps the record that makes the session
// skein's. The handle's key is claude's short id for the session. An earlier
// start that left a session running with no record is settled first: that
// session is the one returned, and no second one starts.
func (l *Launcher) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	if err := l.trustFirst(ctx, c); err != nil {
		return spec.Handle{}, err
	}
	argv, err := Argv(c)
	if err != nil {
		return spec.Handle{}, err
	}
	// before anything runs: a session with no record is one no List finds
	path, err := l.startingPath(project, agent)
	if err != nil {
		return spec.Handle{}, err
	}
	p, left, err := inHand(path)
	if err != nil {
		return spec.Handle{}, err
	}
	if left {
		ss, err := l.sessions(ctx)
		if err != nil {
			return spec.Handle{}, fmt.Errorf("an earlier start of %s may still run, and claude's sessions could not be read: %w", agent, err)
		}
		switch s, err := p.made(ss); {
		case err == nil:
			return l.keep(ctx, project, agent, path, p, s)
		case !errors.Is(err, errNoSession):
			return spec.Handle{}, fmt.Errorf("an earlier start of %s: %w", agent, err)
		}
	}
	if p, err = l.begin(ctx, path, argv, c.Dir); err != nil {
		return spec.Handle{}, err
	}
	out, err := l.runner()(ctx, argv)
	if err != nil {
		return spec.Handle{}, err
	}
	s, err := l.started(ctx, out, p)
	if err != nil {
		return spec.Handle{}, err
	}
	return l.keep(ctx, project, agent, path, p, s)
}

// keep records s as agent's, and ends the start in hand at path.
func (l *Launcher) keep(ctx context.Context, project, agent, path string, p starting, s session) (spec.Handle, error) {
	r := record{Launcher: Name, Project: project, Agent: agent, ID: s.key(), SessionID: s.SessionID, Name: s.Name, Dir: p.Dir, At: time.Now().UTC()}
	if err := l.writeRecord(r); err != nil {
		// The session runs and no record names it, so skein would list it
		// as a person's (R2). It is closed, as tmux closes a session it could
		// not label, whether or not the start was cancelled meanwhile.
		err = fmt.Errorf("keeping the record of %s's session %s: %w", agent, r.ID, err)
		if stop := l.stop(context.WithoutCancel(ctx), r.ID); stop != nil {
			err = errors.Join(err, fmt.Errorf("session %s still runs with no record, since it could not be stopped (end it with claude stop %s): %w", r.ID, r.ID, stop))
		}
		return spec.Handle{}, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return spec.Handle{}, fmt.Errorf("%s's session %s is recorded, and its start could not be marked done: %w", agent, r.ID, err)
	}
	return handle(agent, r.ID, r.SessionID), nil
}

// backgrounded is the line claude --bg prints for the session it started,
// "backgrounded · <short id> · <name>", read whatever bytes a terminal's
// encoding made of the dots.
var backgrounded = regexp.MustCompile(`(?m)^\s*backgrounded\W+([0-9a-f]{8})(?:\W|$)`)

// started is the session p's start, which printed out, made: the one its
// backgrounded line names, or, where no such line reads, the one claude's
// list shows it made. The list also gives the session id, where it can be
// read.
func (l *Launcher) started(ctx context.Context, out []byte, p starting) (session, error) {
	ss, listErr := l.sessions(ctx)
	if m := backgrounded.FindSubmatch(out); m != nil {
		id := string(m[1])
		if s, ok := live(ss)[id]; ok {
			return s, nil
		}
		// the list is the session id's only source: a start is not failed
		// for want of it
		return session{ID: id, Kind: background, Name: p.Name}, nil
	}
	printed := head(strings.TrimSpace(string(out)))
	if listErr != nil {
		return session{}, fmt.Errorf("claude --bg did not name the session it started (it printed %q), and its list could not be read, so the next start looks for it first: %w", printed, listErr)
	}
	s, err := p.made(ss)
	if err != nil {
		return session{}, fmt.Errorf("claude --bg did not name the session it started (it printed %q): %w", printed, err)
	}
	return s, nil
}

// sameFolder is whether a and b are one folder, however each is spelled.
func sameFolder(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// Resume is a start with the runtime's resume command line: claude --bg
// --resume <session id> continues the session under its own id, for the
// project its record names.
func (l *Launcher) Resume(ctx context.Context, h spec.Handle, c spec.Command) (spec.Handle, error) {
	if flagValue(c.Argv, "--resume") == "" {
		return spec.Handle{}, errors.New("a resume needs the runtime's --resume command line")
	}
	if err := spec.CheckHandle(Name, h); err != nil {
		return spec.Handle{}, err
	}
	r, ok, err := l.recordOf(h.Key)
	if err != nil {
		return spec.Handle{}, err
	}
	if !ok {
		return spec.Handle{}, fmt.Errorf("skein has no record of %s's session %s, so it does not resume it: start %s again", h.Agent, h.Key, h.Agent)
	}
	return l.Start(ctx, r.Project, r.Agent, c)
}

// Send is not this launcher's: nothing outside a background session types
// into it.
func (*Launcher) Send(context.Context, spec.Handle, string) error {
	return spec.ErrNotSupported
}
