package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// reachRoster is what is wrong between this machine and each remote launcher
// the roster at file uses, and the caller skein is to each. A roster
// that does not load, or names none, gives neither: placeRoster says the first.
func reachRoster(ctx context.Context, d paths.Dirs, file string) (warnings, actsAs []string) {
	if file == "" {
		return nil, nil
	}
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return nil, nil
	}
	t, err := rostertree.Load(rostertree.Paths{Roster: file, Machine: mp, Dirs: d}) // a roster that is not there does not load
	if err != nil {
		return nil, nil
	}
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, nil
	}
	return lifecycle.Reach(ctx, l, t.Formation.Project)
}

// rosterOrphans are what the launchers of the roster at file made for
// agents it no longer declares. A roster that does not load names none:
// placeRoster says why.
func rosterOrphans(ctx context.Context, d paths.Dirs, file string) ([]DoctorOrphan, error) {
	t := loadedRoster(d, file)
	if t == nil {
		return nil, nil
	}
	found, _, err := orphansOf(ctx, d, t, declaredIn(t))
	if err != nil {
		return nil, err
	}
	out := make([]DoctorOrphan, 0, len(found))
	for _, o := range found {
		out = append(out, DoctorOrphan{Launcher: o.Launcher, Agent: o.Agent, Workspace: o.Name, Kept: o.Kept})
	}
	return out, nil
}

// readWorkspaces fills r's layouts and orphans from the roster at file, and
// its unread with what could not be read of either.
func readWorkspaces(ctx context.Context, d paths.Dirs, file string, r *DoctorReport) {
	if layouts, err := rosterLayouts(d, file); err != nil {
		r.Unread = append(r.Unread, "the roster's layouts: "+err.Error())
	} else {
		r.Layouts = append(r.Layouts, layouts...)
	}
	if orphans, err := rosterOrphans(ctx, d, file); err != nil {
		r.Unread = append(r.Unread, "the workspaces skein made: "+err.Error())
	} else {
		r.Orphans = append(r.Orphans, orphans...)
	}
	if unseen, err := rosterUnseen(d, file); err != nil {
		r.Unread = append(r.Unread, "skein's records of its workspaces: "+err.Error())
	} else {
		r.Unseen = append(r.Unseen, unseen...)
	}
}

// rosterUnseen are the records the launchers of the roster at file keep of
// workspaces their last listing did not hold.
func rosterUnseen(d paths.Dirs, file string) ([]DoctorUnseen, error) {
	t := loadedRoster(d, file)
	if t == nil {
		return nil, nil
	}
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, err
	}
	found, err := lifecycle.Unseen(l, t.Formation.Project)
	if err != nil {
		return nil, err
	}
	declared := declaredIn(t)
	out := make([]DoctorUnseen, 0, len(found))
	for _, u := range found {
		out = append(out, DoctorUnseen{Launcher: u.Launcher, Agent: u.Agent, Workspace: u.Name, Since: u.Since, Declared: declared(u.Agent), Record: u.Path})
	}
	return out, nil
}

// printUnseen is a line for each unseen record: since when, and what
// becomes of it. Only the agent's own stop or start finds its workspace
// gone, so the record of an agent no longer in the roster is a person's.
func printUnseen(found []DoctorUnseen) {
	for _, u := range found {
		since := u.Since.UTC().Format("2006-01-02 15:04Z")
		what := fmt.Sprintf("%s's %s workspace has not been in its list since %s: skein keeps the record until %s's next stop or start finds it gone",
			u.Agent, u.Launcher, since, u.Agent)
		if !u.Declared {
			what = fmt.Sprintf("%s's %s workspace has not been in its list since %s, and %s is not in the roster, so nothing of skein's forgets the record: it is a person's to clear, %s",
				u.Agent, u.Launcher, since, u.Agent, u.Record)
		}
		con.Log("%s %s %s", con.Column("unseen", 14), u.Workspace, con.Attn(what))
	}
}

// rosterLayouts are the layouts the launchers of the roster at file give
// its agents' workspaces, with what each costs.
func rosterLayouts(d paths.Dirs, file string) ([]DoctorLayout, error) {
	t := loadedRoster(d, file)
	if t == nil {
		return nil, nil
	}
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, err
	}
	uses, err := lifecycle.Layouts(l, t.Agents())
	if err != nil {
		return nil, err
	}
	out := make([]DoctorLayout, 0, len(uses))
	for _, u := range uses {
		out = append(out, DoctorLayout{Launcher: u.Launcher, Layout: u.Layout, Agents: u.Agents, Cost: u.Cost})
	}
	return out, nil
}

// printLayouts is a line for each layout the roster's agents have, and
// what it costs.
func printLayouts(ls []DoctorLayout) {
	for _, l := range ls {
		con.Log("%s %s %s: %s · %s", con.Column("layout", 14), l.Launcher, l.Layout, someAgents(l.Agents), con.Note(l.Cost))
	}
}

// loadedRoster is the roster at file with this machine's config, in d, or nil
// when there is none or it does not load.
func loadedRoster(d paths.Dirs, file string) *roster.Tree {
	if file == "" {
		return nil
	}
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return nil
	}
	if t, err := rostertree.Load(rostertree.Paths{Roster: file, Machine: mp, Dirs: d}); err == nil {
		return t
	}
	return nil
}

// printOrphans is a line for each orphan: what setup does with it.
func printOrphans(found []DoctorOrphan) {
	var gone []string
	for _, o := range found {
		if o.Kept != "" {
			con.Log("%s %s", con.Column("orphan", 14), con.Attn(keptLine(o.Workspace, o.Kept)))
			continue
		}
		gone = append(gone, o.Workspace)
	}
	archives := names.Expand(names.Tool + " {init}")
	switch len(gone) {
	case 0:
	case 1:
		o := found[slices.IndexFunc(found, func(o DoctorOrphan) bool { return o.Kept == "" })]
		con.Log("%s %s %s", con.Column("orphan", 14), o.Workspace, con.Attn(fmt.Sprintf("%s's %s workspace, not in the roster: %s archives it", o.Agent, o.Launcher, archives)))
	default:
		con.Log("%s %s", con.Column("orphan", 14), con.Attn(fmt.Sprintf("%d workspaces of agents not in the roster: %s; %s archives each", len(gone), strings.Join(gone, ", "), archives)))
	}
}

// placeRoster adds each roster agent at file to the home it would start in
// now, and is a warning for each it cannot place, and for each whose folder
// that home's runtime has not trusted, which a start would sit at the trust
// dialog of. No roster is no warning: doctor is the machine's.
func placeRoster(ctx context.Context, d paths.Dirs, file string, found account.Found, homes []DoctorHome) []string {
	if _, err := os.Stat(file); file == "" || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return []string{"the roster's homes: " + err.Error()}
	}
	t, err := rostertree.Load(rostertree.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil {
		return []string{"the roster's homes: " + doctor.FailedFile(err, file, mp) + " does not load: " + doctor.FirstLine(err.Error())}
	}
	warn, hooks := []string(nil), lifecycle.HookSet{}
	for _, a := range t.Formation.Agents {
		e, err := t.Resolve(a.Name)
		if err != nil {
			warn = append(warn, a.Name+": "+err.Error())
			continue
		}
		pl := found.Place(e.Account)
		if pl.Err != nil {
			warn = append(warn, a.Name+": "+account.Pathless(pl.Err))
			continue
		}
		for i := range homes {
			if homes[i].Label == pl.Home {
				homes[i].Agents = append(homes[i].Agents, a.Name)
			}
		}
		cs, _ := spec.Wired.Runtime("").Homes.HomesOf(found.Homes)
		dir, err := t.Formation.AgentDir(d, a)
		if err != nil {
			continue
		}
		if root := untrustedIn(ctx, GitRead, cs, pl.Home, dir); root != "" {
			warn = append(warn, fmt.Sprintf("%s: Claude in %s has not trusted %s, so a start sits at its trust dialog: run claude there once and trust the folder", a.Name, pl.Home, root))
		}
		if w := unacceptedNote(ctx, cs, pl.Home, e.Mode); w != "" {
			warn = append(warn, fmt.Sprintf("%s: the runtime in %s has not accepted %s, so a start sits at its acceptance dialog%s", a.Name, pl.Home, e.Mode, w))
		}
		warn = append(warn, hooks.Add(ctx, a.Name, dir, e.Env["PATH"])...)
	}
	return append(warn, hooks.Lines()...)
}
