// Package worktrees is doctor's reading of each agent's worktree for the
// protected folders (11.5, #1831, wired by #909): the location walk, handed
// the roster's own rule, run over the agents whose folder is there, and told
// in doctor's words. It sits between the walk, of doctor's domain, and the
// roster's rule, which doctor's domain does not import, so neither imports
// the other.
package worktrees

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/doctor/location"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Agents are the roster's agents in f, each with the folder it works in
// under d.
func Agents(f *formation.Formation, d paths.Dirs) []location.Agent {
	var out []location.Agent
	for _, a := range f.Agents {
		if dir, err := f.AgentDir(d, a); err == nil {
			out = append(out, location.Agent{Name: a.Name, Worktree: dir})
		}
	}
	return out
}

// Protected are the folders no worktree may reach: skein's own folder, where
// machine.toml is, and the hooks of the plugin every session is given, under
// plugin. One not known ("") is left out.
func Protected(skein, plugin string) []location.Protected {
	var out []location.Protected
	if skein != "" {
		out = append(out, location.Protected{Name: "the skein folder", Path: skein})
	}
	if plugin != "" {
		out = append(out, location.Protected{Name: "the hooks", Path: filepath.Join(plugin, "hooks")})
	}
	return out
}

// Reaches is the roster's location rule (roster.CheckLocation) asked of a
// link's target: the first protected folder it is, holds or lies inside.
func Reaches(target string, protected []location.Protected) (string, bool) {
	held := make([]roster.Protected, 0, len(protected))
	for _, p := range protected {
		held = append(held, roster.Protected{Name: p.Name, Path: p.Path})
	}
	for _, f := range roster.CheckLocation([]roster.Place{{Key: "link", Path: target}}, held) {
		return f.Protected.Name, true
	}
	return "", false
}

// Read walks the worktree of each of agents whose folder disk finds, for a
// link or a copy that reaches one of protected: each finding a warning with
// its fix, and each path the walk could not read an unread line. An agent
// whose folder is not there yet is no finding and nothing unread.
func Read(disk location.Disk, agents []location.Agent, protected []location.Protected) (warnings, unread []string) {
	var there []location.Agent
	for _, a := range agents {
		if _, err := disk.ReadDir(a.Worktree); !errors.Is(err, fs.ErrNotExist) {
			there = append(there, a)
		}
	}
	if len(there) == 0 {
		return nil, nil
	}
	r := location.Check(disk, Reaches, there, protected)
	for _, f := range r.Findings {
		warnings = append(warnings, f.Text+"; "+f.Fix)
	}
	for _, u := range r.Unread {
		unread = append(unread, u.Agent+"'s worktree: "+u.Path+": "+u.Why)
	}
	return warnings, unread
}
