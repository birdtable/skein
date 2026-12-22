package lifecycle

// One project's launchers when its agents do not all run on one,
// and the helpers that see through it: the Mux moved here from package
// launcher, since it holds no adapter, only launchers it is handed.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	ws "github.com/birdtable/skein/internal/kernel/workspace"
)

// The Mux is a spec.Router, a launcher of launchers.
var _ spec.Router = (*Mux)(nil)

// Mux is one project's launchers when its agents do not all run on one: a start goes to the agent's launcher, a handle to the launcher
// that wrote it, and List is every launcher's list. With one launcher in
// use it does what that launcher does.
type Mux struct {
	// Default is the project's launcher.
	Default string
	// Pick is the launcher an agent runs on, "" for Default.
	Pick func(agent string) string
	// By are the launchers in use, by name, Default among them.
	By map[string]spec.Launcher
}

// Name is the project's launcher's.
func (m *Mux) Name() string { return m.Default }

// Capabilities are the project's launcher's.
func (m *Mux) Capabilities() spec.LauncherCaps { return m.By[m.Default].Capabilities() }

func (m *Mux) of(name string) (spec.Launcher, error) {
	l, ok := m.By[name]
	if !ok {
		return nil, fmt.Errorf("there is no launcher called %q in use here", name)
	}
	return l, nil
}

func (m *Mux) forAgent(agent string) (spec.Launcher, error) {
	name := ""
	if m.Pick != nil {
		name = m.Pick(agent)
	}
	if name == "" {
		name = m.Default
	}
	return m.of(name)
}

// For is the launcher agent runs on (spec.Router).
func (m *Mux) For(agent string) (spec.Launcher, error) { return m.forAgent(agent) }

// Each is every launcher in use, in the order of their names (spec.Router).
func (m *Mux) Each() []spec.Launcher {
	out := make([]spec.Launcher, 0, len(m.By))
	for _, n := range slices.Sorted(maps.Keys(m.By)) {
		out = append(out, m.By[n])
	}
	return out
}

// Names are the launchers in use, the project's first.
func (m *Mux) Names() []string {
	var out []string
	for n := range m.By {
		if n != m.Default {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return append([]string{m.Default}, out...)
}

// Start is the agent's launcher's.
func (m *Mux) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	l, err := m.forAgent(agent)
	if err != nil {
		return spec.Handle{}, err
	}
	return l.Start(ctx, project, agent, c)
}

// OnWhich is the launcher agent runs on: l itself, or the one a Router,
// as a Mux, picks.
func OnWhich(l spec.Launcher, agent string) spec.Launcher {
	if r, ok := spec.RoleOf[spec.Router](l); ok {
		if one, err := r.For(agent); err == nil {
			return one
		}
	}
	return l
}

// Remote is whether agent runs on a launcher on another machine: its folder
// is the launcher's to make, so none is read or made here.
func Remote(l spec.Launcher, agent string) bool { return OnWhich(l, agent).Capabilities().Remote }

// Provide is the agent's launcher's, spec.ErrNotSupported where its spec.LauncherCaps make
// no folder.
func (m *Mux) Provide(ctx context.Context, w ws.Workspace) (ws.Provided, error) {
	l, err := m.forAgent(w.Agent)
	if err != nil {
		return ws.Provided{}, err
	}
	return Provide(ctx, l, w)
}

// Provide is l's own folder for w, the one way every launcher's folder is
// asked for: a Mux asks the agent's launcher. w is resolved first
// (workspace.Resolve), so every launcher is handed the same folder and
// branch for one request, and an answer that names another is an error,
// as a launcher that named the folder its own way would make an agent's
// folder where a resume does not look. Where l's spec.LauncherCaps make no
// folder, the answer is spec.ErrNotSupported with the folder and branch
// skein's own worktree takes.
func Provide(ctx context.Context, l spec.Launcher, w ws.Workspace) (ws.Provided, error) {
	if r, ok := spec.RoleOf[spec.Router](l); ok {
		one, err := r.For(w.Agent)
		if err != nil {
			return ws.Provided{}, err
		}
		return Provide(ctx, one, w)
	}
	w = ws.Resolve(w, "")
	p, ok := spec.RoleOf[spec.WorkspaceProvider](l)
	if !ok || !l.Capabilities().Workspace {
		return ws.Provided{Dir: w.Dir, Branch: w.Branch}, spec.ErrNotSupported
	}
	got, err := p.Provide(ctx, w)
	if err != nil {
		return got, err
	}
	if (w.Dir != "" && got.Dir != w.Dir) || got.Branch != w.Branch {
		return got, fmt.Errorf("%s made %s's folder %s on %s, not %s on %s, the folder and branch every launcher makes for it",
			l.Name(), w.Agent, got.Dir, got.Branch, w.Dir, w.Branch)
	}
	return got, nil
}

// Resume is the handle's launcher's.
func (m *Mux) Resume(ctx context.Context, h spec.Handle, c spec.Command) (spec.Handle, error) {
	l, err := m.of(h.Launcher)
	if err != nil {
		return spec.Handle{}, err
	}
	return l.Resume(ctx, h, c)
}

// Close is the handle's launcher's.
func (m *Mux) Close(ctx context.Context, h spec.Handle, grace time.Duration) error {
	l, err := m.of(h.Launcher)
	if err != nil {
		return err
	}
	return l.Close(ctx, h, grace)
}

// Send is the handle's launcher's.
func (m *Mux) Send(ctx context.Context, h spec.Handle, text string) error {
	l, err := m.of(h.Launcher)
	if err != nil {
		return err
	}
	return l.Send(ctx, h, text)
}

// Screen is the handle's launcher's, where it can read a pane.
func (m *Mux) Screen(ctx context.Context, h spec.Handle) (string, error) {
	l, err := m.of(h.Launcher)
	if err != nil {
		return "", err
	}
	s, ok := spec.ScreenOf(l)
	if !ok {
		return "", spec.ErrNotSupported
	}
	return s.Screen(ctx, h)
}

// PressEnter is the handle's launcher's, where it can press a key.
func (m *Mux) PressEnter(ctx context.Context, h spec.Handle) error {
	l, err := m.of(h.Launcher)
	if err != nil {
		return err
	}
	s, ok := spec.ScreenOf(l)
	if !ok {
		return spec.ErrNotSupported
	}
	return s.PressEnter(ctx, h)
}

// State is the handle's launcher's.
func (m *Mux) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	l, err := m.of(h.Launcher)
	if err != nil {
		return spec.Holding{Is: spec.HoldUnread}, h, err
	}
	return l.State(ctx, h)
}

// Retire is the handle's launcher's, where it has something to retire.
func (m *Mux) Retire(ctx context.Context, project string, h spec.Handle, s spec.Settled) error {
	l, err := m.of(h.Launcher)
	if err != nil {
		return err
	}
	return Retire(ctx, l, project, h, s)
}

// List is every launcher's. One this build does not run holds nothing, and any other failure is the list's.
func (m *Mux) List(ctx context.Context, project string) ([]spec.Handle, error) {
	var all []spec.Handle
	for _, n := range m.Names() {
		hs, err := m.By[n].List(ctx, project)
		if errors.Is(err, spec.ErrNotRun) || errors.Is(err, spec.ErrNotBuilt) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		all = append(all, hs...)
	}
	return all, nil
}

// ListAll is every launcher's, and unread while one in use cannot list
// other projects' sessions.
func (m *Mux) ListAll(ctx context.Context) ([]spec.Labelled, error) {
	var all []spec.Labelled
	for _, n := range m.Names() {
		al, ok := spec.RoleOf[spec.AllLister](m.By[n])
		if !ok {
			return nil, fmt.Errorf("the %s launcher cannot list other projects' sessions", n)
		}
		ls, err := al.ListAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		all = append(all, ls...)
	}
	return all, nil
}

// OneAsk is whether every launcher in use is a spec.OneAsker: then
// ListAll is List's ask over every project, and a round reads it once.
func (m *Mux) OneAsk() bool {
	for _, l := range m.By {
		if _, ok := spec.RoleOf[spec.OneAsker](l); !ok {
			return false
		}
	}
	return true
}

// Orphans is every launcher's that has them, in the order of its names.
func (m *Mux) Orphans(ctx context.Context, project string, declared func(string) bool) ([]spec.Orphan, error) {
	var all []spec.Orphan
	for _, n := range m.Names() {
		found, err := orphansIn(ctx, m.By[n], project, declared)
		if errors.Is(err, spec.ErrNotRun) || errors.Is(err, spec.ErrNotBuilt) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		all = append(all, found...)
	}
	return all, nil
}

// ArchiveOrphan is the orphan's launcher's.
func (m *Mux) ArchiveOrphan(ctx context.Context, project string, o spec.Orphan) error {
	l, err := m.of(o.Launcher)
	if err != nil {
		return err
	}
	return ArchiveOrphan(ctx, l, project, o)
}

// Moves is every launcher's that moves, each asked of the agents it hosts.
func (m *Mux) Moves(ctx context.Context, project string, agents []string) ([]spec.Move, error) {
	by := m.split(agents)
	var all []spec.Move
	for _, n := range m.Names() {
		if len(by[n]) == 0 {
			continue
		}
		found, err := movesIn(ctx, m.By[n], project, by[n])
		if errors.Is(err, spec.ErrNotRun) || errors.Is(err, spec.ErrNotBuilt) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		all = append(all, found...)
	}
	return all, nil
}

// Move is the move's launcher's.
func (m *Mux) Move(ctx context.Context, project string, mv spec.Move) error {
	l, err := m.of(mv.Launcher)
	if err != nil {
		return err
	}
	return MoveOne(ctx, l, project, mv)
}

// split is agents by the launcher each runs on.
func (m *Mux) split(agents []string) map[string][]string {
	by := map[string][]string{}
	for _, a := range agents {
		n := ""
		if m.Pick != nil {
			n = m.Pick(a)
		}
		if n == "" {
			n = m.Default
		}
		by[n] = append(by[n], a)
	}
	return by
}

// Layouts is every launcher's that has layouts, each of the agents it hosts.
func (m *Mux) Layouts(agents []string) ([]spec.LayoutUse, error) {
	by := m.split(agents)
	var all []spec.LayoutUse
	for _, n := range m.Names() {
		if len(by[n]) == 0 {
			continue
		}
		uses, err := Layouts(m.By[n], by[n])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		all = append(all, uses...)
	}
	return all, nil
}

// Layouts is l's, for a launcher whose workspaces have layouts, and none
// for one whose do not.
func Layouts(l spec.Launcher, agents []string) ([]spec.LayoutUse, error) {
	if r, ok := spec.RoleOf[spec.LayoutReporter](l); ok {
		return r.Layouts(agents)
	}
	return nil, nil
}

// movesIn is l's, for a launcher whose workspaces have layouts, and none
// for one whose do not: the Mux's ask of each of its launchers.
// observe.Moves is the read a command makes.
func movesIn(ctx context.Context, l spec.Launcher, project string, agents []string) ([]spec.Move, error) {
	if mv, ok := spec.RoleOf[spec.Mover](l); ok {
		return mv.Moves(ctx, project, agents)
	}
	return nil, nil
}

// MoveOne is l's spec.Move, and refused for a launcher that moves nothing.
func MoveOne(ctx context.Context, l spec.Launcher, project string, m spec.Move) error {
	if mv, ok := spec.RoleOf[spec.Mover](l); ok {
		return mv.Move(ctx, project, m)
	}
	return fmt.Errorf("the %s launcher moves nothing: %w", l.Name(), spec.ErrKept)
}

// Unseen is every launcher's that keeps records.
func (m *Mux) Unseen(project string) ([]spec.UnseenRecord, error) {
	var all []spec.UnseenRecord
	for _, n := range m.Names() {
		found, err := Unseen(m.By[n], project)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		all = append(all, found...)
	}
	return all, nil
}

// Unseen is l's, for a launcher that keeps records, and none for one that
// does not.
func Unseen(l spec.Launcher, project string) ([]spec.UnseenRecord, error) {
	if u, ok := spec.RoleOf[spec.Unseer](l); ok {
		return u.Unseen(project)
	}
	return nil, nil
}

// orphansIn is l's, for a launcher that leaves something behind, and none
// for one that does not: the Mux's ask of each of its launchers.
// observe.Orphans is the read a command makes.
func orphansIn(ctx context.Context, l spec.Launcher, project string, declared func(string) bool) ([]spec.Orphan, error) {
	if o, ok := spec.RoleOf[spec.Orphaner](l); ok {
		return o.Orphans(ctx, project, declared)
	}
	return nil, nil
}

// ArchiveOrphan is l's, and refused for a launcher that names no orphans.
func ArchiveOrphan(ctx context.Context, l spec.Launcher, project string, o spec.Orphan) error {
	if a, ok := spec.RoleOf[spec.Orphaner](l); ok {
		return a.ArchiveOrphan(ctx, project, o)
	}
	return fmt.Errorf("the %s launcher archives nothing: %w", l.Name(), spec.ErrKept)
}

// Retire is l's Retire, for a launcher that has one, and nothing for one
// that does not: a launcher that made nothing has nothing to retire, and
// is not asked. One that retires refuses an unsettled s itself, before it
// runs anything.
func Retire(ctx context.Context, l spec.Launcher, project string, h spec.Handle, s spec.Settled) error {
	if r, ok := spec.RoleOf[spec.Retirer](l); ok {
		return r.Retire(ctx, project, h, s)
	}
	return nil
}

// A Reacher is a launcher that can say whether it is reachable and usable.
type Reacher interface {
	Reach(ctx context.Context, project string) []string
}

// Reachers are the launchers in l that are Reachers, one by one through a
// spec.Router, as the Mux.
func Reachers(l spec.Launcher) []Reacher {
	var out []Reacher
	if r, ok := spec.RoleOf[spec.Router](l); ok {
		for _, one := range r.Each() {
			out = append(out, Reachers(one)...)
		}
		return out
	}
	if r, ok := spec.RoleOf[Reacher](l); ok {
		out = append(out, r)
	}
	return out
}

// An Actor is a launcher that acts as a caller the launcher itself names: what
// skein does through it is done as that caller, within that caller's limits,
// and it is never hidden. Scope is what skein touches through it.
type Actor interface {
	ActsAs(ctx context.Context) (string, error)
	Scope() string
}

// Actors are the launchers in l that are Actors, one by one through a
// spec.Router, as the Mux.
func Actors(l spec.Launcher) []Actor {
	var out []Actor
	if r, ok := spec.RoleOf[spec.Router](l); ok {
		for _, one := range r.Each() {
			out = append(out, Actors(one)...)
		}
		return out
	}
	if a, ok := spec.RoleOf[Actor](l); ok {
		out = append(out, a)
	}
	return out
}

// Reach is what is wrong between this machine and each of l's Reachers for
// project, and the caller skein is to each of its Actors, a line and its
// scope in turn; an Actor whose caller can't be read is left out.
func Reach(ctx context.Context, l spec.Launcher, project string) (warnings, actsAs []string) {
	for _, r := range Reachers(l) {
		warnings = append(warnings, r.Reach(ctx, project)...)
	}
	for _, a := range Actors(l) {
		if line, err := a.ActsAs(ctx); err == nil {
			actsAs = append(actsAs, line, a.Scope())
		}
	}
	return warnings, actsAs
}
