package superset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/layout"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Launcher is the launcher through Superset's CLI. Each
// agent gets a workspace of its own in the project's Superset project,
// named <project>-<agent>, tagged skein:<project>, on the project's own
// checkout (--checkout local), and its claude runs in a terminal of that
// workspace with skein's exact command line.
//
// A workspace is skein's when three things agree: the tag, the name, and
// the record skein wrote when it made it, which holds the workspace's id.
// Superset gives a second workspace the same name without a word,
// and anyone can type a tag, so neither alone is ownership: a workspace
// with the tag and no record is a person's, and is never listed, closed or
// archived.
type Launcher struct {
	Run spec.Runner
	// Project is Superset's project for skein's project: its id, or its
	// name. "" is the project of skein's project's own name.
	Project string
	// Records is skein's state folder. Each workspace skein made has a
	// record at <Records>/<project>/superset/<agent>.json.
	Records string
	// Env is the environment the sessions inherit, as a tmux server's
	// sessions do: Superset's terminal is the person's login shell, which
	// knows none of it. nil is the one the start's context carries.
	Env func(string) string
	// Folder is the folder a start of agent would run in now, from the
	// roster, "" for an agent the roster does not name. nil names none.
	// It is where an agent started before folders were kept is looked for.
	Folder func(agent string) string
	// Layout is the layout agent's workspace is to have, a word of
	// internal/kernel/layout: the agent's own, else the project's. nil, or
	// "", is clone.
	Layout func(agent string) string
	// Alive is skein's own reading of whether agent's session runs, as
	// status reads it (Claude's session list and its pid), asked about dir,
	// the folder its record says it ran in: runs, or what could not be read.
	// nil reads nothing, and leaves Superset's terminal list the
	// only word.
	Alive func(ctx context.Context, agent, dir string) (runs bool, unread string)

	resolved map[string]string
	// marked is the records this launcher instance (one command, or one
	// watch round) marked unseen, by project/agent: only a later instance
	// forgets one.
	marked map[string]bool

	// snapErr is the snapshot that failed, kept for this instance.
	snapMu  sync.Mutex
	snapErr error

	// memo is what this launcher knows of Superset's terminals, shared
	// with every launcher its factory made (seen.go); listMu lets one
	// terminals list run at a time.
	memo     *terminalMemory
	memoOnce sync.Once
	left     sync.Map // what each agent's last start left open, old.go
	listMu   sync.Mutex
}

// supersetState is what a Superset handle keeps beside its workspace: the
// terminal the session runs in, which lives until the session ends.
type supersetState struct {
	Terminal string `json:"terminal,omitempty"`
	// Project is the fleet whose records hold the agent, where the
	// handle's maker knew it: State keeps an ended terminal's answer there.
	Project string `json:"project,omitempty"`
}

// A supersetRecord is what skein keeps of a workspace it made.
type supersetRecord struct {
	Workspace string `json:"workspace"`
	Project   string `json:"supersetProject"`
	Name      string `json:"name"`
	Terminal  string `json:"terminal,omitempty"`
	// Old are the terminals before it a start left open.
	Old []string `json:"old,omitempty"`
	// Closed is the last terminal of the agent's skein closed itself.
	Closed string `json:"closed,omitempty"`
	// Dir is the folder the terminal runs in; "" in a record from before
	// it was kept.
	Dir string `json:"dir,omitempty"`
	// Layout is the layout that made the workspace; "" in a record from
	// before layouts, which were all clone.
	Layout string    `json:"layout,omitempty"`
	At     time.Time `json:"at"`
	// Unseen is when a listing first did not hold the workspace; zero while
	// every listing has.
	Unseen time.Time `json:"unseen,omitzero"`
	// Ended is the record's terminal as terminals list last read it, ended
	// with its exit code, or no longer listed: an ended terminal never runs
	// again, so a command in a process of its own answers it from here and
	// asks Superset nothing. Nil while no list has read it ended.
	Ended *endedTerminal `json:"ended,omitempty"`
}

// An endedTerminal is a terminal terminals list read as exited, and its
// exit code, or listed no more.
type endedTerminal struct {
	Terminal string `json:"terminal"`
	Exit     int    `json:"exit"`
	// NoExit is a terminal its workspace's list no longer named, or a
	// workspace gone: ended, with no exit code Superset kept. Superset 2
	// lists live terminals alone, so an ended one reads so every time.
	NoExit bool `json:"noExit,omitempty"`
}

// layoutName is the layout that made the workspace r names.
func (r supersetRecord) layoutName() string {
	if r.Layout == "" {
		return layout.Clone
	}
	return r.Layout
}

// Name is "superset".
func (*Launcher) Name() string { return "superset" }

// Capabilities is what it can do: Superset hosts a command line in a
// terminal, can type into it, and tags its workspaces. It owns no resume of
// its own, and its host keeps a workspace across a restart.
func (*Launcher) Capabilities() spec.LauncherCaps {
	return spec.LauncherCaps{Argv: true, Send: true, Labels: true, Survives: true, Kept: "terminal"}
}

// tagPrefix begins every label skein puts on a workspace, whichever
// project's it is.
const tagPrefix = "skein:"

// Tag is the label a project's workspaces carry.
func Tag(project string) string { return tagPrefix + project }

// WorkspaceName is the name of agent's workspace: <project>-<agent>, as
// the sidebar shows it. The tag and the record, not the name, say whose it
// is.
func WorkspaceName(project, agent string) string { return project + "-" + agent }

// NoSupersetProject stands in an argv for a project id that could not be
// found.
const NoSupersetProject = "<superset project id>"

var uuidLike = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// projectID is the id of the Superset project the workspaces go in: s.Project
// when it is an id, else the project on this machine of that name, or of
// skein's project's name.
func (s *Launcher) projectID(ctx context.Context, project string) (string, error) {
	want := s.Project
	if want == "" {
		want = project
	}
	if uuidLike.MatchString(want) {
		return want, nil
	}
	if id, ok := s.resolved[want]; ok {
		return id, nil
	}
	out, err := s.Run(ctx, []string{"superset", "projects", "list", "--local", "--json"})
	if err != nil {
		return "", fmt.Errorf("reading Superset's projects: %w", err)
	}
	var ps []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &ps); err != nil {
		return "", fmt.Errorf("reading Superset's projects: %w", err)
	}
	var ids []string
	for _, p := range ps {
		if p.Name == want {
			ids = append(ids, p.ID)
		}
	}
	switch len(ids) {
	case 0:
		return "", fmt.Errorf("Superset has no project called %q on this machine: make one with superset projects create --local --name %s --import <its folder>, or set [superset] project in skein.toml", want, want)
	case 1:
	default:
		return "", fmt.Errorf("Superset has %d projects called %q: set [superset] project in skein.toml to the id of one (superset projects list)", len(ids), want)
	}
	if s.resolved == nil {
		s.resolved = map[string]string{}
	}
	s.resolved[want] = ids[0]
	return ids[0], nil
}

// Start runs c in agent's workspace: the one skein made before, while it
// still stands, else a new one, made in agent's layout and recorded first.
// A workspace that stands in another layout than agent's is moved: archived
// once no terminal runs in it, and made again in agent's layout.
func (s *Launcher) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	defer s.forgetSeen()
	// the line goes first: one a shell cannot carry makes no workspace
	script, err := s.agentScript(project, agent, foundProgram(ctx))
	if err != nil {
		script = "" // the agent runs, and Superset shows no state for it
	}
	line, err := s.line(ctx, c, script)
	if err != nil {
		return spec.Handle{}, fmt.Errorf("the session's command for Superset: %w", err)
	}
	lay, err := s.layoutOf(agent)
	if err != nil {
		return spec.Handle{}, err
	}
	if p, ok := lay.(preparer); ok {
		if err := p.Prepare(ctx, s, project); err != nil {
			return spec.Handle{}, err
		}
	}
	name := WorkspaceName(project, agent)
	rec, err := s.readRecord(project, agent)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return spec.Handle{}, err
	}
	dir := c.Dir
	if dir != "" {
		dir = filepath.Clean(dir)
		if err := s.alone(ctx, project, agent, dir); err != nil {
			return spec.Handle{}, err
		}
	}
	before, err := s.workspaces(ctx, project)
	if err != nil {
		return spec.Handle{}, err
	}
	if standing := recorded(rec, before, name); standing != "" && rec.layoutName() != lay.Name() {
		if before, err = s.movedAtStart(ctx, project, agent, rec.Dir, lay, standing, before); err != nil {
			return spec.Handle{}, err
		}
		rec = supersetRecord{}
	}
	ws := lay.Find(rec, before, name)
	if ws != "" && !rec.Unseen.IsZero() {
		rec.Unseen = time.Time{} // listed again: it was never gone
		if err := s.writeRecord(project, agent, rec); err != nil {
			return spec.Handle{}, fmt.Errorf("recording workspace %s for %s: %w", ws, agent, err)
		}
	}
	if ws == "" {
		if rec, err = lay.Create(ctx, s, project, agent, name, before); err != nil {
			return spec.Handle{}, err
		}
		ws = rec.Workspace
		if err := s.writeRecord(project, agent, rec); err != nil {
			return spec.Handle{}, fmt.Errorf("recording workspace %s for %s: %w", ws, agent, err)
		}
	}
	left := s.closeOld(ctx, project, agent, ws, rec)
	rec.Old = nil
	for _, l := range left {
		rec.Old = append(rec.Old, l.term)
	}
	argv := []string{"superset", "terminals", "create", "--local", "--workspace", ws, "--command", line, "--json"}
	if c.Dir != "" {
		argv = slices.Insert(argv, 6, "--cwd", c.Dir)
	}
	out, err := s.Run(ctx, argv)
	if err != nil {
		return spec.Handle{}, err
	}
	var term struct {
		TerminalID string `json:"terminalId"`
	}
	if err := json.Unmarshal(out, &term); err != nil || term.TerminalID == "" {
		// the terminal was made and runs, though which it is was not read
		return spec.NewHandle(s.Name(), agent, ws, supersetState{Project: project}), fmt.Errorf("reading the terminal superset made for %s: %w", agent, orNoID(err))
	}
	h := spec.NewHandle(s.Name(), agent, ws, supersetState{Terminal: term.TerminalID, Project: project})
	rec.Terminal, rec.Dir = term.TerminalID, dir
	if err := s.writeRecord(project, agent, rec); err != nil {
		return h, fmt.Errorf("recording terminal %s for %s: %w", term.TerminalID, agent, err)
	}
	s.show(ctx, ws, term.TerminalID)
	s.putAway(ctx, project, agent, ws, term.TerminalID, left)
	return h, nil
}

// ErrSharedFolder is a start refused because another agent's session runs
// in the folder it would run in.
var ErrSharedFolder = errors.New("another agent runs in its folder")

// alone is nil unless another agent of project has a live terminal in dir,
// which two agents would share, each overwriting the other's work: then
// the start is refused, naming that agent, before anything is made. The
// agent's own record never refuses it, so a restart goes ahead. A live
// record with no folder, from before folders were kept, is looked up
// (oldDir) and refuses when that is dir, or when no folder can be found
// for it. Nothing found is written into the record: its folder is
// recorded by its next start.
func (s *Launcher) alone(ctx context.Context, project, agent, dir string) error {
	recs, err := s.records(project)
	if err != nil {
		return err
	}
	others, unknown := sharers(recs, agent, dir)
	if len(others) == 0 {
		return nil
	}
	live, err := s.liveTerminals(ctx)
	if err != nil {
		return fmt.Errorf("could not read whether %s runs in %s, where %s would: %w", strings.Join(others, ", "), dir, agent, err)
	}
	var wss map[string]workspace
	var wsErr error
	read := false
	for _, a := range others {
		r := recs[a]
		if !live[r.Workspace][r.Terminal] {
			continue
		}
		if r.Dir == "" {
			if !read && s.rosterDir(a) == "" {
				wss, wsErr = s.workspaces(ctx, project)
				read = true
			}
			folder, why := s.oldDir(a, r.Workspace, wss, wsErr)
			if folder == "" {
				return fmt.Errorf("%w: %s started before its folder was recorded, and its folder can't be told (%s), so whether it runs in %s can't be told, and %s was not started there: its folder is recorded at its next start", ErrSharedFolder, a, why, dir, agent)
			}
			r.Dir = folder
			same, err := sameDir(r.Dir, dir)
			if err != nil {
				unknown[a] = err
			} else if !same {
				continue
			}
		}
		if err := unknown[a]; err != nil {
			return fmt.Errorf("%w: %s runs in %s, and whether that is %s can't be told (%w), so %s was not started there", ErrSharedFolder, a, r.Dir, dir, err, agent)
		}
		return fmt.Errorf("%w: %s runs in %s, so %s was not started there: two agents in one folder overwrite each other's work", ErrSharedFolder, a, r.Dir, agent)
	}
	return nil
}

// sharers is every agent of recs but agent with a terminal whose record
// may put it in dir, in name order: its folder is dir, it has no folder
// recorded, or its folder can't be compared with dir. unknown holds why
// for each of the last, which may be the same folder.
func sharers(recs map[string]supersetRecord, agent, dir string) (others []string, unknown map[string]error) {
	unknown = map[string]error{}
	for _, a := range sortedKeys(recs) {
		r := recs[a]
		if a == agent || r.Terminal == "" {
			continue
		}
		same, err := sameDir(r.Dir, dir)
		if r.Dir == "" || same || err != nil {
			others = append(others, a)
		}
		if r.Dir != "" && err != nil {
			unknown[a] = err
		}
	}
	return others, unknown
}

// rosterDir is the folder the roster gives agent, "" for none.
func (s *Launcher) rosterDir(agent string) string {
	if s.Folder == nil {
		return ""
	}
	return s.Folder(agent)
}

// oldDir is the folder an agent started before folders were kept runs in:
// the roster's folder for it, the same a start of it would compute now, and
// failing that the path of its workspace when that is a worktree of its own,
// where the path is the folder. A local workspace is the project's own
// checkout, whatever folder its terminal was given, so its path says nothing
// of where the agent runs. "" and why when neither tells.
func (s *Launcher) oldDir(agent, ws string, got map[string]workspace, err error) (folder, why string) {
	if d := s.rosterDir(agent); d != "" {
		return d, ""
	}
	switch w, ok := got[ws]; {
	case err != nil:
		return "", "the roster has no folder for it, and " + strings.TrimSpace(err.Error())
	case !ok:
		return "", "the roster has no folder for it, and Superset's list of workspaces does not hold " + ws
	case w.Type != "worktree":
		return "", "the roster has no folder for it, and its workspace is a " + w.Type + " one, whose path is the project's checkout, not where the session runs"
	case w.WorktreePath == "":
		return "", "the roster has no folder for it, and its worktree workspace has no path"
	default:
		return w.WorktreePath, ""
	}
}

// sameDir is whether a and b are one folder, each through its links: a
// macOS temp folder is /var under one name and /private/var under another.
// A side it cannot resolve is an error, never "the same" or
// "another": go-files confine.Resolve reads no folder by its spelling.
// An empty a is no folder, and not the same.
func sameDir(a, b string) (bool, error) {
	if a == "" {
		return false, nil
	}
	ra, err := realDir(a)
	if err != nil {
		return false, err
	}
	rb, err := realDir(b)
	return err == nil && ra == rb, err
}

func realDir(p string) (string, error) {
	if !filepath.IsAbs(p) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		p = wd + string(filepath.Separator) + p // not filepath.Abs, which cleans a .. by its spelling
	}
	return confine.Resolve(p)
}

// keepMade records the workspace a create that failed made all the same:
// one that timed out had still made it (third live trial), and with no
// record it would be a person's, never archived, beside the next start's.
// A workspace is the create's when it carries the name and the tag and
// was not there before it ran. rec is the record the create would have
// written, less its workspace. err is the create's, returned either way.
func (s *Launcher) keepMade(ctx context.Context, project, agent string, rec supersetRecord, before map[string]workspace, err error) error {
	after, lerr := s.workspaces(ctx, project)
	if lerr != nil {
		return err
	}
	var made []string
	for wid, w := range after {
		if _, was := before[wid]; !was && w.Name == rec.Name {
			made = append(made, wid)
		}
	}
	if len(made) != 1 {
		return err
	}
	rec.Workspace, rec.At = made[0], time.Now().UTC()
	if werr := s.writeRecord(project, agent, rec); werr != nil {
		return err
	}
	return fmt.Errorf("%w; it made workspace %s all the same, which the next start runs in", err, made[0])
}

func orNoID(err error) error {
	if err == nil {
		return errors.New("its answer has no id")
	}
	return err
}

// Resume is not Superset's: a resume is a new start with the runtime's
// resume command line, in the same workspace.
func (*Launcher) Resume(context.Context, spec.Handle, spec.Command) (spec.Handle, error) {
	return spec.Handle{}, spec.ErrNotSupported
}

// Close closes the session's terminal, which ends its process: the caller
// has seen it stand down clean, or its process had already ended. The
// workspace stays, for a resume in it; Retire archives it. A terminal or
// workspace already gone is closed.
//
// The desktop's pane that shows the terminal is closed with it, which ends
// the terminal too: terminals close alone leaves the pane, dead, and every
// start opens another. Where no pane shows it, or the panes can't
// be read or closed, terminals close ends it as before.
func (s *Launcher) Close(ctx context.Context, h spec.Handle, _ time.Duration) error {
	defer s.forgetSeen()
	st, err := s.handleState(h)
	if err != nil {
		return err
	}
	term := st.Terminal
	if term == "" {
		return nil
	}
	if not, err := s.notOurs(ctx, h, st); err != nil || not {
		return err
	}
	if ps, err := s.panes(ctx, h.Key); err == nil {
		closed := false
		for _, p := range ps {
			if p.Terminal != term {
				continue
			}
			_, err := s.Run(ctx, []string{"superset", "panes", "close", "--workspace", h.Key, "--pane", p.ID})
			closed = closed || err == nil
		}
		if closed {
			s.keepClosed(h, st)
			return nil
		}
	}
	_, err = s.Run(ctx, []string{"superset", "terminals", "close", "--local", "--workspace", h.Key, "--terminal", term})
	if notFound(err) {
		return nil
	}
	if err == nil {
		s.keepClosed(h, st)
	}
	return err
}

// A deskPane is a pane of the desktop app that shows a terminal.
type deskPane struct{ ID, Terminal string }

// panes reads the desktop's terminal panes in workspace ws, every tab's.
func (s *Launcher) panes(ctx context.Context, ws string) ([]deskPane, error) {
	out, err := s.Run(ctx, []string{"superset", "panes", "list", "--workspace", ws, "--json"})
	if err != nil {
		return nil, err
	}
	var got struct {
		Tabs []struct {
			Panes []struct {
				ID         string `json:"id"`
				TerminalID string `json:"terminalId"`
			} `json:"panes"`
		} `json:"tabs"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		return nil, fmt.Errorf("reading superset's panes: %w", err)
	}
	var ps []deskPane
	for _, t := range got.Tabs {
		for _, p := range t.Panes {
			if p.ID != "" && p.TerminalID != "" {
				ps = append(ps, deskPane{ID: p.ID, Terminal: p.TerminalID})
			}
		}
	}
	return ps, nil
}

// tidy readies a workspace skein made for a start: it closes the pane of each
// of closed, terminals skein just closed, which Superset 1.x leaves, and opens
// a tab for a terminal that runs with no pane, which a person could not see.
// It is the desktop's layout, not the session: what can't be read or done is
// left as it is, and the start goes on. Any other pane may be a person's.
func (s *Launcher) tidy(ctx context.Context, ws string, closed []string) {
	live, err := s.running(ctx, ws)
	if err != nil {
		return
	}
	ps, err := s.panes(ctx, ws)
	if err != nil {
		return
	}
	shown := map[string]bool{}
	for _, p := range ps {
		if live[p.Terminal] {
			shown[p.Terminal] = true
			continue
		}
		if !slices.Contains(closed, p.Terminal) {
			continue
		}
		_, _ = s.Run(ctx, []string{"superset", "panes", "close", "--workspace", ws, "--pane", p.ID}) //nolint:errcheck // the layout; the start goes on
	}
	for _, t := range sortedKeys(live) {
		if !shown[t] {
			_, _ = s.Run(ctx, []string{"superset", "panes", "new-tab", "--workspace", ws, "--terminal", t}) //nolint:errcheck // the layout; the start goes on
		}
	}
}

// show opens a tab for terminal term where no pane of workspace ws shows
// it: Superset 1.38's terminals create mostly opens none, and a session no
// pane shows can't be seen (e2e's live check found it). Like tidy, it is
// the layout: what can't be read or done is left, and the start stands.
func (s *Launcher) show(ctx context.Context, ws, term string) {
	ps, err := s.panes(ctx, ws)
	if err != nil {
		return
	}
	for _, p := range ps {
		if p.Terminal == term {
			return
		}
	}
	_, _ = s.Run(ctx, []string{"superset", "panes", "new-tab", "--workspace", ws, "--terminal", term}) //nolint:errcheck // the layout; the start stands
}

// Retire archives a workspace skein made, once its agent stood down clean
// and pushed, as s says, and Close has ended it; an unsettled s is
// refused, archiving nothing. The layout that made it archives it, and
// refuses one whose archive would remove a folder (cloneLayout.Archive). A
// workspace something still holds is kept with its record, and ErrKept says
// why (archive).
func (s *Launcher) Retire(ctx context.Context, project string, h spec.Handle, settled spec.Settled) error {
	return step.Act(ctx, func(ctx context.Context) error { return s.retire(ctx, project, h, settled) })
}

func (s *Launcher) retire(ctx context.Context, project string, h spec.Handle, settled spec.Settled) error {
	if err := spec.CheckHandle(s.Name(), h); err != nil {
		return err
	}
	if err := settled.Check(); err != nil {
		return err
	}
	got, err := s.workspaces(ctx, project)
	if err != nil {
		return err
	}
	w, ok := got[h.Key]
	if !ok {
		return s.missing(project, h.Agent, h.Key)
	}
	rec, err := s.readRecord(project, h.Agent)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if rec.Workspace != h.Key {
		rec = supersetRecord{} // not the record's workspace: held to clone's rule
	}
	lay, err := layoutNamed(rec.Layout)
	if err != nil {
		return err
	}
	if err := lay.Archive(ctx, s, project, h.Agent, w); err != nil {
		return err
	}
	return s.removeRecord(project, h.Agent, h.Key)
}

// Send types text into the terminal, submitted.
func (s *Launcher) Send(ctx context.Context, h spec.Handle, text string) error {
	term, err := s.typedAt(h)
	if err != nil {
		return err
	}
	_, err = s.Run(ctx, []string{"superset", "terminals", "send", "--local", "--workspace", h.Key, "--terminal", term, "--text", text})
	return err
}

// Screen is the text h's terminal shows, as superset terminals read gives it.
func (s *Launcher) Screen(ctx context.Context, h spec.Handle) (string, error) {
	term, err := s.typedAt(h)
	if err != nil {
		return "", err
	}
	out, err := s.Run(ctx, []string{"superset", "terminals", "read", "--local", "--workspace", h.Key, "--terminal", term, "--json"})
	if err != nil {
		return "", err
	}
	var got struct {
		Text *string `json:"text"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		return "", fmt.Errorf("reading what superset's terminal shows: %w", err)
	}
	if got.Text == nil {
		return "", errors.New("reading what superset's terminal shows: the answer holds no text")
	}
	return *got.Text, nil
}

// PressEnter presses Enter in h's terminal.
func (s *Launcher) PressEnter(ctx context.Context, h spec.Handle) error {
	return step.Act(ctx, func(ctx context.Context) error {
		term, err := s.typedAt(h)
		if err != nil {
			return err
		}
		_, err = s.Run(ctx, []string{"superset", "terminals", "send", "--local", "--workspace", h.Key, "--terminal", term, "--keys", "enter"})
		return err
	})
}

// typedAt is the terminal h's keys go to, refused where h holds none.
func (s *Launcher) typedAt(h spec.Handle) (string, error) {
	term, err := s.terminal(h)
	if err == nil && term == "" {
		err = fmt.Errorf("superset's handle for %s has no terminal: read it again with List", h.Agent)
	}
	return term, err
}

func (s *Launcher) terminal(h spec.Handle) (string, error) {
	st, err := s.handleState(h)
	return st.Terminal, err
}

// handleState is what h holds of Superset's.
func (s *Launcher) handleState(h spec.Handle) (supersetState, error) {
	if err := spec.CheckHandle(s.Name(), h); err != nil {
		return supersetState{}, err
	}
	var st supersetState
	if len(h.State) > 0 {
		if err := json.Unmarshal(h.State, &st); err != nil {
			return supersetState{}, fmt.Errorf("superset's handle for %s: %w", h.Agent, err)
		}
	}
	return st, nil
}

// keptEnd is the ended answer h's record keeps for term, its exit code
// read by an earlier terminals list, and false where it keeps none.
func (s *Launcher) keptEnd(st supersetState, h spec.Handle, term string) (spec.Holding, bool) {
	if st.Project == "" {
		return spec.Holding{}, false
	}
	r, err := s.readRecord(st.Project, h.Agent)
	if err != nil || r.Workspace != h.Key || r.Ended == nil || r.Ended.Terminal != term {
		return spec.Holding{}, false
	}
	if r.Ended.NoExit {
		return spec.Holding{Is: spec.HoldGone}, true
	}
	code := r.Ended.Exit
	return spec.Holding{Is: spec.HoldGone, Exit: &code}, true
}

// keepEnd keeps on h's record that term ended with code, nil where
// Superset kept none, where the record is still term's: a record a later
// start wrote names its own terminal. A write that fails is left: the next
// command asks Superset again.
func (s *Launcher) keepEnd(st supersetState, h spec.Handle, term string, code *int) {
	if st.Project == "" {
		return
	}
	r, err := s.readRecord(st.Project, h.Agent)
	if err != nil || r.Workspace != h.Key || r.Terminal != term {
		return
	}
	r.Ended = &endedTerminal{Terminal: term, NoExit: code == nil}
	if code != nil {
		r.Ended.Exit = *code
	}
	_ = s.writeRecord(st.Project, h.Agent, r) //nolint:errcheck // a cache: a lost write asks Superset again
}

// A workspace is the part of superset workspaces list skein reads.
type workspace struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
	Type      string `json:"type"`
	Tags      any    `json:"tags"`
	// WorktreePath is the folder of a worktree workspace; of a local one it
	// is the project's checkout.
	WorktreePath string `json:"worktreePath"`
}

// tagged is whether w carries tag. Superset prints the tags as one string,
// comma-separated, and a list is read too.
func (w workspace) tagged(tag string) bool {
	switch t := w.Tags.(type) {
	case string:
		for _, s := range strings.Split(t, ",") {
			if strings.TrimSpace(s) == tag {
				return true
			}
		}
	case []any:
		for _, s := range t {
			if s == tag {
				return true
			}
		}
	}
	return false
}

// skeinTagged is whether w carries a label skein puts on a workspace, for
// any project: a workspace skein made, or one a person labelled as skein's,
// either way not one skein leaves out of its own.
func (w workspace) skeinTagged() bool {
	var tags []string
	switch t := w.Tags.(type) {
	case string:
		tags = strings.Split(t, ",")
	case []any:
		for _, s := range t {
			if s, ok := s.(string); ok {
				tags = append(tags, s)
			}
		}
	}
	for _, s := range tags {
		if strings.HasPrefix(strings.TrimSpace(s), tagPrefix) {
			return true
		}
	}
	return false
}

// workspaces are the workspaces on this machine tagged for project, by id.
// "" is every project's, each still to be held to its own tag.
func (s *Launcher) workspaces(ctx context.Context, project string) (map[string]workspace, error) {
	argv := []string{"superset", "workspaces", "list", "--local", "--json"}
	if project != "" {
		argv = slices.Insert(argv, 4, "--tag", Tag(project))
	}
	out, err := s.Run(ctx, argv)
	if err != nil {
		return nil, err
	}
	var ws []workspace
	if err := json.Unmarshal(out, &ws); err != nil {
		return nil, fmt.Errorf("reading superset's workspaces: %w", err)
	}
	m := map[string]workspace{}
	for _, w := range ws {
		if project == "" || w.tagged(Tag(project)) {
			m[w.ID] = w
		}
	}
	return m, nil
}

// List is every workspace skein made for project and still holds: tagged
// skein:<project>, named for the agent, and the one its record names.
func (s *Launcher) List(ctx context.Context, project string) ([]spec.Handle, error) {
	got, err := s.listedWorkspaces(ctx, project)
	if err != nil {
		return nil, err
	}
	recs, err := s.records(project)
	if err != nil {
		return nil, err
	}
	var hs []spec.Handle
	for _, agent := range sortedKeys(recs) {
		r := recs[agent]
		if w, ok := got[r.Workspace]; ok && w.Name == WorkspaceName(project, agent) {
			hs = append(hs, spec.NewHandle(s.Name(), agent, w.ID, supersetState{Terminal: r.Terminal, Project: project}))
		}
	}
	return hs, nil
}

// ListAll is every project's workspaces skein made whose session's
// terminal is still live, for the machine cap: the list of the
// workspaces List reads too, and the snapshot State reads (seen.go).
func (s *Launcher) ListAll(ctx context.Context) ([]spec.Labelled, error) {
	got, err := s.listedWorkspaces(ctx, "")
	if err != nil {
		return nil, err
	}
	all, err := s.allRecords()
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	live, err := s.seenTerminals(ctx)
	if err != nil {
		return nil, err
	}
	var out []spec.Labelled
	for _, project := range sortedKeys(all) {
		for _, agent := range sortedKeys(all[project]) {
			r := all[project][agent]
			w, ok := got[r.Workspace]
			if !ok || !w.tagged(Tag(project)) || w.Name != WorkspaceName(project, agent) || !live[r.Workspace][r.Terminal] {
				continue
			}
			out = append(out, spec.Labelled{Project: project, Handle: spec.NewHandle(s.Name(), agent, w.ID, supersetState{Terminal: r.Terminal, Project: project})})
		}
	}
	return out, nil
}

// liveTerminals is superset snapshot's terminals, by workspace.
func (s *Launcher) liveTerminals(ctx context.Context) (map[string]map[string]bool, error) {
	out, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	var snap struct {
		Workspaces []struct {
			ID        string `json:"id"`
			Terminals []struct {
				ID string `json:"id"`
			} `json:"terminals"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(out, &snap); err != nil {
		return nil, fmt.Errorf("reading superset's snapshot: %w", err)
	}
	m := map[string]map[string]bool{}
	for _, w := range snap.Workspaces {
		m[w.ID] = map[string]bool{}
		for _, t := range w.Terminals {
			m[w.ID][t.ID] = true
		}
	}
	return m, nil
}

// State reads the workspace's terminals: held while the session's terminal
// runs, gone once it has ended (with its status where Superset kept one) or
// the workspace is gone, and unread when Superset could not be asked. A
// terminal the snapshot lists is held; one it doesn't is asked of its
// workspace's terminals list once, and that answer stands while the
// snapshots go on not listing it (seen.go). An ended terminal's answer,
// with its exit code, is kept on the agent's record too (keepEnd), and so
// is a terminal the list names no more, or a workspace gone, with no code:
// Superset 2 lists live terminals alone. A command in a process of its own
// reads it there; a live or unread terminal is asked as before.
func (s *Launcher) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	st, err := s.handleState(h)
	if err != nil {
		return spec.Holding{}, h, err
	}
	term := st.Terminal
	if term == "" {
		return spec.Holding{Is: spec.HoldGone}, h, nil
	}
	live, serr := s.seenTerminals(ctx)
	if serr == nil {
		if live[h.Key][term] {
			return spec.Holding{Is: spec.HoldHeld}, h, nil
		}
		if hold, ok := s.mem().goneAnswer(h.Key, term); ok {
			return hold, h, nil
		}
		if hold, ok := s.keptEnd(st, h, term); ok {
			s.mem().rememberGone(h.Key, term, hold)
			return hold, h, nil
		}
	}
	ts, err := s.terminals(ctx, h.Key)
	switch {
	case notFound(err):
		s.keepEnd(st, h, term, nil)
		return spec.Holding{Is: spec.HoldGone}, h, nil
	case err != nil:
		return spec.Holding{Is: spec.HoldUnread}, h, err
	}
	hold := spec.Holding{Is: spec.HoldGone}
	for _, t := range ts {
		if t.TerminalID != term {
			continue
		}
		if !t.Exited {
			return spec.Holding{Is: spec.HoldHeld}, h, nil
		}
		code := t.ExitCode
		hold.Exit = &code
	}
	s.keepEnd(st, h, term, hold.Exit) // ended with its code, or listed no more: gone either way, and kept
	if serr == nil {
		s.mem().rememberGone(h.Key, term, hold)
	}
	return hold, h, nil
}

// A session is a terminal of superset terminals list.
type session struct {
	TerminalID string `json:"terminalId"`
	Exited     bool   `json:"exited"`
	ExitCode   int    `json:"exitCode"`
}

// terminals is superset terminals list for workspace ws.
func (s *Launcher) terminals(ctx context.Context, ws string) ([]session, error) {
	s.listMu.Lock()
	defer s.listMu.Unlock()
	out, err := s.Run(ctx, []string{"superset", "terminals", "list", "--local", "--workspace", ws, "--json"})
	if err != nil {
		return nil, err
	}
	var ts struct {
		Sessions []session `json:"sessions"`
	}
	if err := json.Unmarshal(out, &ts); err != nil {
		return nil, fmt.Errorf("reading superset's terminals: %w", err)
	}
	return ts.Sessions, nil
}

// running is the terminals in workspace ws that have not exited.
func (s *Launcher) running(ctx context.Context, ws string) (map[string]bool, error) {
	ts, err := s.terminals(ctx, ws)
	if err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for _, t := range ts {
		if !t.Exited {
			live[t.TerminalID] = true
		}
	}
	return live, nil
}

// held is why agent's workspace ws is in use, "" when nothing says it is: a
// terminal Superset lists as running in it, else skein's own reading of
// agent's session, asked about dir, the folder its record says the session
// ran in. Live on Superset 1.40.0, the terminal list was empty for a
// workspace a Claude session ran in as a child of the app, so the list is
// not the only word. live is whether a source says it runs. A reading that
// can't be made holds it all the same, named, and is not live; a terminal
// list that can't be read is an error, which leaves everything as it is.
//
// A process whose folder is the workspace's is not read: a process's folder
// takes lsof on macOS, which is slow across a machine's processes, and a
// clone workspace's folder is the project's clone, every agent's.
func (s *Launcher) held(ctx context.Context, agent, dir, ws string) (why string, live bool, err error) {
	terms, err := s.running(ctx, ws)
	if err != nil {
		return "", false, err
	}
	if len(terms) > 0 {
		return stillRuns, true, nil
	}
	if s.Alive == nil || agent == "" {
		return "", false, nil
	}
	switch runs, unread := s.Alive(ctx, agent, dir); {
	case unread != "":
		return fmt.Sprintf("whether %s's session runs could not be read (%s), so it is held as running", agent, unread), false, nil
	case runs:
		return fmt.Sprintf("Superset lists no terminal in it, and skein's own reading of %s's session (Claude's session list and its pid) says it runs", agent), true, nil
	}
	return "", false, nil
}

// notFound is Superset's answer for a workspace this host does not hold.
func notFound(err error) bool {
	var e *ExitError
	return errors.As(err, &e) && strings.Contains(e.Stderr, "not found")
}

func (s *Launcher) recordDir(project string) (string, error) {
	if s.Records == "" {
		return "", errors.New("the superset launcher has no state folder to keep its workspaces in")
	}
	if !safeLabel.MatchString(project) {
		return "", fmt.Errorf("%q is not a fleet's name", project)
	}
	return filepath.Join(s.Records, project, "superset"), nil
}

var safeLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func (s *Launcher) recordPath(project, agent string) (string, error) {
	d, err := s.recordDir(project)
	if err != nil {
		return "", err
	}
	if !safeLabel.MatchString(agent) {
		return "", fmt.Errorf("%q is not an agent name", agent)
	}
	return filepath.Join(d, agent+".json"), nil
}

func (s *Launcher) readRecord(project, agent string) (supersetRecord, error) {
	p, err := s.recordPath(project, agent)
	if err != nil {
		return supersetRecord{}, err
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state
	if err != nil {
		return supersetRecord{}, err
	}
	var r supersetRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return supersetRecord{}, fmt.Errorf("%s: %w", p, err)
	}
	return r, nil
}

func (s *Launcher) writeRecord(project, agent string, r supersetRecord) error {
	p, err := s.recordPath(project, agent)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	return write.File(p, append(b, '\n'), write.Mode(0o600))
}

// missing is what a listing that does not hold ws, agent's recorded
// workspace, does to the record. One listing is no proof it is
// gone: a host that is restarting answers [] for a moment. The first marks
// the record unseen, with the time; a later launcher instance (one command,
// or one watch round) whose listing still does not hold it forgets it.
// This instance's second never does.
func (s *Launcher) missing(project, agent, ws string) error {
	rec, err := s.readRecord(project, agent)
	if errors.Is(err, os.ErrNotExist) || (err == nil && rec.Workspace != ws) {
		return nil
	}
	if err != nil {
		return err
	}
	key := project + "/" + agent
	switch {
	case rec.Unseen.IsZero():
		rec.Unseen = time.Now().UTC()
		if s.marked == nil {
			s.marked = map[string]bool{}
		}
		s.marked[key] = true
		return s.writeRecord(project, agent, rec)
	case s.marked[key]:
		return nil
	}
	return s.removeRecord(project, agent, ws)
}

// Unseen are project's records whose workspace a listing did not hold,
// sorted by agent, for doctor.
func (s *Launcher) Unseen(project string) ([]spec.UnseenRecord, error) {
	recs, err := s.records(project)
	if err != nil {
		return nil, err
	}
	var out []spec.UnseenRecord
	for _, agent := range sortedKeys(recs) {
		if r := recs[agent]; !r.Unseen.IsZero() {
			p, _ := s.recordPath(project, agent)
			out = append(out, spec.UnseenRecord{Launcher: s.Name(), Agent: agent, Key: r.Workspace, Name: r.Name, Since: r.Unseen, Path: p})
		}
	}
	return out, nil
}

// removeRecord forgets the workspace ws of agent, and nothing newer.
func (s *Launcher) removeRecord(project, agent, ws string) error {
	r, err := s.readRecord(project, agent)
	if errors.Is(err, os.ErrNotExist) || (err == nil && r.Workspace != ws) {
		return nil
	}
	if err != nil {
		return err
	}
	if d, err := s.agentFolder(project, agent); err == nil {
		_ = os.RemoveAll(d) //nolint:errcheck // scripts and links of the launcher's own, written again at a start
	}
	p, _ := s.recordPath(project, agent)
	return os.Remove(p)
}

// records are project's records, by agent.
func (s *Launcher) records(project string) (map[string]supersetRecord, error) {
	d, err := s.recordDir(project)
	if err != nil {
		return nil, err
	}
	names, err := filepath.Glob(filepath.Join(d, "*.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]supersetRecord{}
	for _, n := range names {
		agent := strings.TrimSuffix(filepath.Base(n), ".json")
		r, err := s.readRecord(project, agent)
		if err != nil {
			return nil, err
		}
		out[agent] = r
	}
	return out, nil
}

// allRecords are every project's records, by project and agent.
func (s *Launcher) allRecords() (map[string]map[string]supersetRecord, error) {
	if s.Records == "" {
		return nil, errors.New("the superset launcher has no state folder to keep its workspaces in")
	}
	dirs, err := filepath.Glob(filepath.Join(s.Records, "*", "superset"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]supersetRecord{}
	for _, d := range dirs {
		project := filepath.Base(filepath.Dir(d))
		if !safeLabel.MatchString(project) {
			continue
		}
		r, err := s.records(project)
		if err != nil {
			return nil, err
		}
		if len(r) > 0 {
			out[project] = r
		}
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}
