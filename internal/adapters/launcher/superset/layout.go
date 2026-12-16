package superset

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/layout"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Layout is how the Superset launcher lays out an agent's workspace:
// how the workspace is made, how a start finds the one it
// made before, how it is archived, and what it costs Superset's host in
// git. Start, resume, close, state and the folder guard are the
// Superset launcher's, the same for every layout; only these differ.
type Layout interface {
	// Name is the layout's word in skein.toml (internal/kernel/layout).
	Name() string
	// Create makes agent's workspace, named name, and returns the record
	// of it, which Start writes. before is the project's workspaces as
	// read just before, which a create that failed is read against.
	Create(ctx context.Context, s *Launcher, project, agent, name string, before map[string]workspace) (supersetRecord, error)
	// Find is the id of the workspace rec names, when got still holds it
	// as this layout made it, "" when it does not.
	Find(rec supersetRecord, got map[string]workspace, name string) string
	// Archive archives w, agent's workspace, once Retire has seen agent
	// settled. A workspace whose archive would remove a folder is refused.
	Archive(ctx context.Context, s *Launcher, project, agent string, w workspace) error
	// Cost is what the layout costs Superset's host in git, in words, from
	// what was measured.
	Cost() string
}

// A preparer is a layout that reads what it needs before a start reads
// anything else, so a start that can't is refused first: clone's project
// id, as every start did before layouts.
type preparer interface {
	Prepare(ctx context.Context, s *Launcher, project string) error
}

// layouts are the layouts the launcher can make, by their word.
var layouts = map[string]Layout{
	layout.Clone:   cloneLayout{},
	layout.Session: sessionLayout{},
}

// layoutNamed is the layout called name; "" is Clone.
func layoutNamed(name string) (Layout, error) {
	if name == "" {
		name = layout.Clone
	}
	if l, ok := layouts[name]; ok {
		return l, nil
	}
	if why := layout.Check("the layout", name); why != "" {
		return nil, fmt.Errorf("%s", why)
	}
	return nil, fmt.Errorf("the superset launcher has no layout called %q", name)
}

// LayoutCost is what layout name costs Superset's host in git, in words,
// for doctor; false for a layout the launcher cannot make.
func LayoutCost(name string) (string, bool) {
	l, err := layoutNamed(name)
	if err != nil {
		return "", false
	}
	return l.Cost(), true
}

// layoutOf is the layout agent's workspace is to have: Layout's answer,
// Clone where nothing says.
func (s *Launcher) layoutOf(agent string) (Layout, error) {
	name := ""
	if s.Layout != nil {
		name = s.Layout(agent)
	}
	return layoutNamed(name)
}

// recorded is the id of the workspace rec names when got still holds it
// under name, "" when it does not: the name and the record, with the tag
// the list was read by, are skein's ownership.
func recorded(rec supersetRecord, got map[string]workspace, name string) string {
	if w, ok := got[rec.Workspace]; ok && rec.Workspace != "" && w.Name == name {
		return w.ID
	}
	return ""
}

// archive archives workspace w of agent, reading it back, since archive
// answers "deleted" even for an id it does not hold (third live trial).
// Just before, it reads again whether anything holds w (held, with the
// folder agent's record names), whoever asked for the archive: a clean
// stop, a move or the sweep. One held is kept, and ErrKept says why.
func (s *Launcher) archive(ctx context.Context, project, agent string, w workspace) error {
	defer s.forgetSeen() // a sweep archives outside a start or a close: the readers' kept list goes too
	dir := ""
	if rec, err := s.readRecord(project, agent); err == nil && rec.Workspace == w.ID {
		dir = rec.Dir
	}
	why, _, err := s.held(ctx, agent, dir, w.ID)
	if err != nil {
		return err
	}
	if why != "" {
		return fmt.Errorf("workspace %s of %s is kept: %s: %w", w.Name, agent, why, spec.ErrKept)
	}
	if _, err := s.Run(ctx, []string{"superset", "workspaces", "archive", w.ID, "--local", "--json"}); err != nil {
		return err
	}
	got, err := s.workspaces(ctx, project)
	if err != nil {
		return err
	}
	if _, still := got[w.ID]; still {
		return fmt.Errorf("superset said it archived workspace %s of %s, and still lists it", w.Name, agent)
	}
	return nil
}

// cloneLayout is a workspace on the project's own checkout (--checkout
// local) in the project's Superset project, tagged skein:<project>: the
// layout every agent had before there were layouts.
type cloneLayout struct{}

// Name is "clone".
func (cloneLayout) Name() string { return layout.Clone }

// Prepare finds the Superset project id the workspace is made in, which
// Create reads again from the launcher's cache.
func (cloneLayout) Prepare(ctx context.Context, s *Launcher, project string) error {
	_, err := s.projectID(ctx, project)
	return err
}

// Create makes a --checkout local workspace in the project's Superset
// project, tagged skein:<project>, and keeps the one a create that failed
// made all the same (keepMade).
func (cloneLayout) Create(ctx context.Context, s *Launcher, project, agent, name string, before map[string]workspace) (supersetRecord, error) {
	id, err := s.projectID(ctx, project)
	if err != nil {
		return supersetRecord{}, err
	}
	out, err := s.Run(ctx, []string{"superset", "workspaces", "create", "--local", "--project", id,
		"--name", name, "--tag", Tag(project), "--checkout", "local", "--json"})
	if err != nil {
		return supersetRecord{}, s.keepMade(ctx, project, agent, supersetRecord{Project: id, Name: name, Layout: layout.Clone}, before, err)
	}
	ws, err := madeID(out)
	if err != nil {
		return supersetRecord{}, fmt.Errorf("reading the workspace superset made for %s: %w", agent, err)
	}
	return supersetRecord{Workspace: ws, Project: id, Name: name, Layout: layout.Clone, At: time.Now().UTC()}, nil
}

// Find is the workspace the record names, while it stands under its name.
func (cloneLayout) Find(rec supersetRecord, got map[string]workspace, name string) string {
	return recorded(rec, got, name)
}

// Archive archives only a workspace on the project's own checkout:
// archiving one on a worktree of its own removes the folder, uncommitted
// work and all, so that one is refused.
func (cloneLayout) Archive(ctx context.Context, s *Launcher, project, agent string, w workspace) error {
	if w.Type != "local" {
		return fmt.Errorf("workspace %s of %s is a %s workspace, whose folder an archive removes: it is left for a person to archive in Superset", w.Name, agent, w.Type)
	}
	return s.archive(ctx, project, agent, w)
}

// Cost is the measured cost of a workspace on the project's clone.
func (cloneLayout) Cost() string {
	return "the project's clone, which Superset's host checks once per repo whatever the number of workspaces on it: about 2 to 3 git launches a minute idle, and its full status, diff and gh cycle while a person works in it"
}

// sessionLayout is a --session workspace: no Superset project, no checkout,
// so no git for Superset's host to poll, tagged skein:<project> once made,
// its terminal in the agent's own folder (--cwd, as every start's). Its own
// folder is a scratch one Superset names for it, ~/.superset/sessions/<name>,
// which its archive removes: the agent's work is in its --cwd folder, never
// there (Superset 1.40.0, read live).
type sessionLayout struct{}

// Name is "session".
func (sessionLayout) Name() string { return layout.Session }

// Create makes a --session workspace, then tags it with workspaces update,
// since --tag needs --project at create. A workspace that can't be
// tagged is archived again: untagged, List could never find it, and nothing
// would archive it.
func (sessionLayout) Create(ctx context.Context, s *Launcher, project, agent, name string, _ map[string]workspace) (supersetRecord, error) {
	out, err := s.Run(ctx, []string{"superset", "workspaces", "create", "--local", "--session", "--name", name, "--json"})
	if err != nil {
		return supersetRecord{}, err
	}
	ws, err := madeID(out)
	if err != nil {
		return supersetRecord{}, fmt.Errorf("reading the workspace superset made for %s: %w", agent, err)
	}
	if _, err := s.Run(ctx, []string{"superset", "workspaces", "update", ws, "--local", "--tag", Tag(project), "--json"}); err != nil {
		if _, aerr := s.Run(ctx, []string{"superset", "workspaces", "archive", ws, "--local", "--json"}); aerr != nil {
			return supersetRecord{}, fmt.Errorf("tagging workspace %s of %s: %w; and archiving it again: %w, so it is left, untagged, for a person to archive in Superset", ws, agent, err, aerr)
		}
		return supersetRecord{}, fmt.Errorf("tagging workspace %s of %s: %w; it was archived again", ws, agent, err)
	}
	return supersetRecord{Workspace: ws, Name: name, Layout: layout.Session, At: time.Now().UTC()}, nil
}

// Find is the workspace the record names, while it stands under its name.
func (sessionLayout) Find(rec supersetRecord, got map[string]workspace, name string) string {
	return recorded(rec, got, name)
}

// Archive archives a session workspace, which holds no folder. One of any
// other type is refused, as clone's rule refuses one that is not local.
func (sessionLayout) Archive(ctx context.Context, s *Launcher, project, agent string, w workspace) error {
	if w.Type != "session" {
		return fmt.Errorf("workspace %s of %s is a %s workspace, and its record says skein made a session one: it is left for a person to archive in Superset", w.Name, agent, w.Type)
	}
	return s.archive(ctx, project, agent, w)
}

// Cost is the measured cost of a session workspace.
func (sessionLayout) Cost() string {
	return "none: a session workspace holds no repo, and Superset's host checks no terminal's folder (0 git launches, idle or active)"
}

// madeID is the id in workspaces create's answer.
func madeID(out []byte) (string, error) {
	var made struct {
		Workspace struct {
			ID string `json:"id"`
		} `json:"workspace"`
	}
	if err := json.Unmarshal(out, &made); err != nil || made.Workspace.ID == "" {
		return "", orNoID(err)
	}
	return made.Workspace.ID, nil
}
