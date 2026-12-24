package cmd

// open, a person taken into an agent's session, where they can talk to it.
// The launcher that holds it takes them there (spec.Attacher); with nobody at
// a terminal, or a launcher that can't, it prints the line and runs nothing.

import (
	"context"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// OpenOptions are open's flags.
type OpenOptions struct {
	File  string
	Agent string
	// Took, where set, is made true once the person was taken into the session.
	Took *bool
}

// Open takes the person at the terminal into o.Agent's session through the
// launcher that holds it, and says how they come back before they go. With no
// person to take (CanAsk), under --dry-run, or for a session its launcher
// can't take them into, it prints the command that opens it instead: claude
// attach in its own config home for a background session, the launcher's own
// line for one it holds. A usage error for an agent the roster does not declare, failed when no opener
// holds its session.
func Open(ctx context.Context, o OpenOptions) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	sr := statusRead{dirs: d}
	readStatus, heldHandle := sr.readStatus, sr.heldHandle
	tree, code := loadTree(d, o.File)
	if tree == nil {
		return code
	}
	f := tree.Formation
	r, homes, code := readStatus(ctx, f)
	if code != 0 {
		return code
	}
	i := slices.IndexFunc(r.Agents, func(s AgentStatus) bool { return s.Name == o.Agent })
	if i < 0 {
		return ending.As(ending.Usage, ui.Die("%s declares no agent called %s", f.Project, o.Agent))
	}
	a := &r.Agents[i]
	t := spec.Target{Project: f.Project, Agent: a.Name, ShortID: a.ID, Live: contract.State(a.State).Running()}
	on := f.Launcher
	if e, err := tree.Resolve(a.Name); err == nil {
		on = e.LauncherOr(f.Launcher)
	}
	var held spec.Launcher
	if t.Live && a.ID == "" {
		held, t.Handle = heldHandle(ctx, tree, a.Name, on)
	}
	for _, h := range homes {
		if h.Label == a.Home {
			t.ConfigDir = h.ConfigDir()
		}
	}
	by, c, ok := spec.First(held, spec.Wired.Runtime("").Open.Openers(), t)
	if !ok {
		why := "it has no live session"
		if t.Live {
			why = "it runs under " + on + ", and " + on + " holds no session of it that skein made"
		}
		return ending.As(ending.Failed, ui.Die("nothing opens %s: %s", a.Name, why))
	}
	why := ""
	if CanAsk() && !ui.Run.DryRun {
		if in := takesIn(held, t.Handle, by); in != nil {
			code := attach(ctx, in, *t.Handle, a.Name, openLine(c), o.Took != nil)
			if o.Took != nil {
				*o.Took = code == 0
			}
			return code
		}
		why = names.Tool + " can't take you there itself, so "
	}
	con.Log("%s", con.Note(why+"open "+a.Name+" through "+by+", in your terminal:"))
	con.Log("%s", con.Action(openLine(c)))
	return 0
}

// takesIn is what takes a person into h, the session the opener by opens, nil
// where the launchers held can't.
func takesIn(held spec.Launcher, h *spec.Handle, by string) spec.Attacher {
	if held == nil || h == nil || by != h.Launcher {
		return nil
	}
	in, ok := spec.AttacherOf(held, *h)
	if !ok {
		return nil
	}
	return in
}

// attach takes the person at this terminal into h, agent's session, through in.
// line is what they run by hand where that fails; app is whether the app waits
// for them.
func attach(ctx context.Context, in spec.Attacher, h spec.Handle, agent, line string, app bool) int {
	back, place := in.Back(ctx, h), ""
	if back == "" {
		place = spec.ShownAt(in, h)
	}
	before, after := takenIn(h.Launcher, agent, place, back, app)
	if before != "" {
		con.Log("%s", con.Note(before))
	}
	t := spec.Terminal{In: os.Stdin, Out: os.Stdout, Err: os.Stderr} //nolint:forbidigo // the person's own terminal, handed to the launcher's program whole
	if err := in.Attach(ctx, h, t); err != nil {
		return ending.As(ending.Failed, ui.Die("%s did not take you to %s: %v. To try it yourself: %s", h.Launcher, agent, err, line))
	}
	if after != "" {
		con.Log("%s", con.Note(after))
	}
	return 0
}

// tmuxLauncher is tmux's name as a handle holds it.
const tmuxLauncher = "tmux"

// takenIn is what a person is told before they are taken into agent's session
// in launcher, and after, where there is more to tell. place is where a window
// of the launcher's own shows it, "" where it was not named; back the keys that
// come back, "" for such a window; app whether skein's app waits for them.
func takenIn(launcher, agent, place, back string, app bool) (before, after string) {
	stays := ""
	if app {
		stays = names.Tool + " stays open where you left it."
	}
	switch {
	case place != "":
		return names.Tool + " brings " + launcherName(launcher) + " forward:\n  " + place, stays
	case back == "":
		return "", agent + " is open in " + launcher + "'s own window."
	case app && launcher == tmuxLauncher:
		keys := back
		if !strings.Contains(keys, "(") {
			keys = strings.NewReplacer("ctrl+", "ctrl-", ", then ", " ").Replace(keys)
		}
		return "Under tmux, " + names.Tool + " attaches to " + agent + "'s session; " + keys + " returns to " + names.Tool + ".", stays
	}
	return agent + " runs in " + launcher + ". " + back + " brings you back, and leaves it running.", ""
}

// heldHandle is the project's launchers, their records under sr's folders,
// which open a handle (nil where they could not be built), and the handle
// agent's launcher holds for it: a Superset workspace's id is not a name
// skein can make up, so only what the list read opens it. tmux's is the
// session's name; nil is none.
func (sr statusRead) heldHandle(ctx context.Context, tree *roster.Tree, agent, on string) (spec.Launcher, *spec.Handle) {
	l, err := projectLaunchers(sr.dirs, tree)
	if err != nil {
		return nil, nil
	}
	hs, err := l.List(ctx, tree.Formation.Project)
	for _, h := range hs {
		if err == nil && h.Agent == agent {
			return l, &h
		}
	}
	if on == "tmux" {
		return l, &spec.Handle{Launcher: on, Agent: agent, Key: spec.SessionName(tree.Formation.Project, agent)}
	}
	return l, nil
}
