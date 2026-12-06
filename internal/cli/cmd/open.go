package cmd

// open, the line that opens an agent's session where a person can talk to
// it, from the launcher that holds it or the runtime's attach.
// It prints the line and runs nothing: attaching is a
// person's, in their terminal.

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// OpenOptions are open's flags.
type OpenOptions struct {
	File  string
	Agent string
}

// Open prints the command that opens o.Agent's session: claude attach in
// its own config home for a background session, the tmux attach line for
// one tmux holds. 64 for an agent the roster does not declare, 69 when no
// opener holds its session.
func Open(o OpenOptions) int {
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
	r, homes, code := readStatus(context.Background(), f)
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
	var held spec.Opener
	if t.Live && a.ID == "" {
		held, t.Handle = heldHandle(context.Background(), tree, a.Name, on)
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
	con.Log("%s", con.Note("open "+a.Name+" through "+by+", in your terminal:"))
	con.Log("%s", con.Action(spec.Wired.Runtime("").Open.Line(c)))
	return 0
}

// heldHandle is the project's launchers, their records under sr's folders,
// which open a handle (nil where they could not be built), and the handle
// agent's launcher holds for it: a Superset workspace's id is not a name
// skein can make up, so only what the list read opens it. tmux's is the
// session's name; nil is none.
func (sr statusRead) heldHandle(ctx context.Context, tree *config.Tree, agent, on string) (spec.Opener, *spec.Handle) {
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
