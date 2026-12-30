package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	ws "github.com/birdtable/skein/internal/kernel/workspace"
)

// The Fake is a spec.Launcher, as every launcher is (#777).
var _ spec.Launcher = (*Launcher)(nil)

// It can read a pane and press Enter too, as tmux can.
var _ spec.Screened = (*Launcher)(nil)

// Launcher is a launcher held in memory, for tests of everything above the
// launchers. It runs nothing. Its Caps are what the test sets.
type Launcher struct {
	mu       sync.Mutex
	sessions map[string]fakeSession
	// Caps is what Capabilities answers, and what Send and Resume honour.
	Caps spec.LauncherCaps
	// Calls is every call made, as "start builder", "send builder: hello".
	Calls []string
	// Started is each started session's Command, by agent, as the last
	// start gave it.
	Started map[string]spec.Command
	// Fail, when set, is returned by the next call named in it ("start").
	Fail map[string]error
	// Label is the name it answers to, "" for fake: two fakes in one Mux
	// are two launchers.
	Label string
	// Outsiders are the sessions skein did not start, by project, and
	// OutsideUnread answers unread instead (outside.go).
	Outsiders     map[string][]spec.Outside
	OutsideUnread bool
	// Mode is a promise of the Launcher's contract the fake breaks, for the
	// contract's own tests; Keeps, the zero Mode, breaks none.
	Mode Mode
	// Dialogs are the screens a session typed "/remote-control" shows, one
	// after another, each taking Enter and nothing else until it closes.
	// Once none is left the session is linked, unless NoLink is set.
	// StuckDialog is a dialog Enter does not close.
	Dialogs             []string
	StuckDialog, NoLink bool
	// Links is each session's Remote Control link, by its key, as the
	// runtime's record would hold it.
	Links   map[string]string
	dialogs map[string][]string
	typed   map[string]string
	// pids is how many sessions have been given a pid, the last one's
	// 4000 past it.
	pids int
}

// A Mode is a promise of the Launcher's contract the fake is made to break:
// a suite that cannot fail proves nothing, so its own tests run it
// against the fake in each Mode and see the promise's row red. The modes
// are for those tests alone; nothing else sets one.
type Mode int

const (
	// Keeps breaks no promise.
	Keeps Mode = iota
	// WrongPID names pid 1 for every session, not the process it runs as,
	// as a launcher that read the wrong pane or the server would.
	WrongPID
	// CloseUnsettled closes a session a stop has no proof for, skipping
	// R3's check, as a launcher that called its own close would.
	CloseUnsettled
	// HidesOutside leaves the sessions skein did not start out of ListAll,
	// as a launcher that lists only its own labelled sessions would.
	HidesOutside
	// ListsTwice lists every session skein started twice in ListAll, as a
	// launcher that joins its own records to its host's list would.
	ListsTwice
)

type fakeSession struct {
	project string
	h       spec.Handle
	exit    *int // the pane's process exited with this, remain-on-exit kept it
	runs    int  // the pid the session runs as, made up: the fake runs nothing
}

// held is a session for project of h, with the next made-up pid. The
// caller holds f.mu.
func (f *Launcher) held(project string, h spec.Handle) fakeSession {
	f.pids++
	return fakeSession{project: project, h: h, runs: 4000 + f.pids}
}

// New is a Launcher that holds nothing and can do everything but resume.
func New() *Launcher {
	return &Launcher{sessions: map[string]fakeSession{}, Fail: map[string]error{},
		Caps: spec.LauncherCaps{Argv: true, Send: true, Labels: true}}
}

// Name is f.Label, or "fake".
func (f *Launcher) Name() string {
	if f.Label != "" {
		return f.Label
	}
	return "fake"
}

// Capabilities is f.Caps.
func (f *Launcher) Capabilities() spec.LauncherCaps { return f.Caps }

func (f *Launcher) call(name, what string) error {
	f.Calls = append(f.Calls, name+" "+what)
	if err := f.Fail[name]; err != nil {
		delete(f.Fail, name)
		return err
	}
	return nil
}

// Start holds a session for agent, labelled for project.
func (f *Launcher) Start(_ context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("start", agent); err != nil {
		return spec.Handle{}, err
	}
	key := c.Name
	if key == "" {
		key = spec.SessionName(project, agent)
	}
	if _, ok := f.sessions[key]; ok {
		return spec.Handle{}, fmt.Errorf("%s is already running", key)
	}
	h := spec.NewHandle(f.Name(), agent, key, nil)
	f.sessions[key] = f.held(project, h)
	if f.Started == nil {
		f.Started = map[string]spec.Command{}
	}
	f.Started[agent] = c
	return h, nil
}

// Resume holds h again, where Caps allow it.
func (f *Launcher) Resume(_ context.Context, h spec.Handle, _ spec.Command) (spec.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.Caps.NativeResume {
		return spec.Handle{}, spec.ErrNotSupported
	}
	if err := f.call("resume", h.Agent); err != nil {
		return spec.Handle{}, err
	}
	project, _, _ := strings.Cut(h.Key, "_")
	f.sessions[h.Key] = f.held(project, h)
	return h, nil
}

// Close lets h go. Closing a closed session is not an error.
func (f *Launcher) Close(_ context.Context, h spec.Handle, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("close", h.Agent); err != nil {
		return err
	}
	if err := spec.RefuseOutside(f.outsideAll(), h); err != nil {
		return err
	}
	if err := spec.CheckHandle(f.Name(), h); err != nil {
		return err
	}
	delete(f.sessions, h.Key)
	return nil
}

// Send records text, where Caps allow it.
func (f *Launcher) Send(_ context.Context, h spec.Handle, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.Caps.Send {
		return spec.ErrNotSupported
	}
	if err := f.call("send", h.Agent+": "+text); err != nil {
		return err
	}
	if _, ok := f.sessions[h.Key]; !ok {
		return fmt.Errorf("%s is not running", h.Key)
	}
	if len(f.dialogs[h.Key]) > 0 {
		return fmt.Errorf("%s's Remote Control dialog took the keys: %q", h.Agent, text)
	}
	if f.typed == nil {
		f.typed, f.dialogs = map[string]string{}, map[string][]string{}
	}
	f.typed[h.Key] = text
	if strings.HasPrefix(text, "/remote-control") {
		f.dialogs[h.Key] = slices.Clone(f.Dialogs)
		f.linked(h)
	}
	return nil
}

// linked gives h a new link once no dialog of its is open.
func (f *Launcher) linked(h spec.Handle) {
	if f.NoLink || len(f.dialogs[h.Key]) > 0 {
		return
	}
	if f.Links == nil {
		f.Links = map[string]string{}
	}
	f.Links[h.Key] += "session_new"
}

// OpenDialog has h's session stand at screen, a dialog open before anything
// is typed into it.
func (f *Launcher) OpenDialog(h spec.Handle, screen string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.typed == nil {
		f.typed, f.dialogs = map[string]string{}, map[string][]string{}
	}
	f.dialogs[h.Key] = []string{screen}
}

// Link is h's Remote Control link, "" for none.
func (f *Launcher) Link(h spec.Handle) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Links[h.Key]
}

// Screen is what h's pane shows: the dialog open in it, else its prompt
// after what was typed last.
func (f *Launcher) Screen(_ context.Context, h spec.Handle) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("screen", h.Agent); err != nil {
		return "", err
	}
	if open := f.dialogs[h.Key]; len(open) > 0 {
		return open[0], nil
	}
	return f.typed[h.Key] + "\n> \n", nil
}

// PressEnter takes what the open dialog's cursor is on, and closes it.
func (f *Launcher) PressEnter(_ context.Context, h spec.Handle) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.Caps.Send {
		return spec.ErrNotSupported
	}
	if err := f.call("enter", h.Agent); err != nil {
		return err
	}
	if open := f.dialogs[h.Key]; len(open) > 0 && !f.StuckDialog {
		f.dialogs[h.Key] = open[1:]
		f.linked(h)
	}
	return nil
}

// List is every session held for project, by key.
func (f *Launcher) List(_ context.Context, project string) ([]spec.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("list", project); err != nil {
		return nil, err
	}
	var out []spec.Handle
	for _, s := range f.sessions {
		if s.project == project {
			out = append(out, s.h)
		}
	}
	slices.SortFunc(out, func(a, b spec.Handle) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// State is whether h is held.
func (f *Launcher) State(_ context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("state", h.Agent); err != nil {
		return spec.Holding{Is: spec.HoldUnread}, h, err
	}
	if s, ok := f.sessions[h.Key]; ok {
		if s.exit != nil {
			return spec.Holding{Is: spec.HoldGone, Exit: s.exit}, h, nil
		}
		return spec.Holding{Is: spec.HoldHeld}, h, nil
	}
	return spec.Holding{Is: spec.HoldGone}, h, nil
}

// PID is the pid the fake names for h's session, as a launcher reads its
// pane's: the one it runs as (RunsAs), or 1 under WrongPID.
func (f *Launcher) PID(ctx context.Context, h spec.Handle) (int, error) {
	pid, err := f.RunsAs(ctx, h)
	if err == nil && f.Mode == WrongPID {
		pid = 1
	}
	return pid, err
}

// RunsAs is the pid h's session runs as, as the process table would read
// it apart from the launcher: made up, one per session held.
func (f *Launcher) RunsAs(_ context.Context, h spec.Handle) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[h.Key]
	if !ok {
		return 0, fmt.Errorf("%s is not running", h.Key)
	}
	return s.runs, nil
}

// ListsAsOne marks ListAll as List's ask over every project (spec.OneAsker),
// as tmux's is.
func (f *Launcher) ListsAsOne() {}

// ListAll is every session held, of every project, and the ones the test
// gave f that skein did not start (R2), each once.
func (f *Launcher) ListAll(context.Context) ([]spec.Labelled, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("listall", ""); err != nil {
		return nil, err
	}
	var out []spec.Labelled
	for _, s := range f.sessions {
		out = append(out, spec.Labelled{Project: s.project, Handle: s.h})
		if f.Mode == ListsTwice {
			out = append(out, spec.Labelled{Project: s.project, Handle: s.h})
		}
	}
	if f.Mode != HidesOutside {
		for project, outs := range f.Outsiders {
			for _, o := range outs {
				out = append(out, spec.Labelled{Project: project, Handle: spec.Handle{Launcher: o.Launcher, Key: o.Key, Version: spec.HandleVersion}})
			}
		}
	}
	slices.SortFunc(out, func(a, b spec.Labelled) int { return strings.Compare(a.Handle.Key, b.Handle.Key) })
	return out, nil
}

// Hold makes f hold a session for project's agent, as another skein, or
// another project, started it: for the tests of counting.
func (f *Launcher) Hold(project, agent string) spec.Handle {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := spec.SessionName(project, agent)
	h := spec.NewHandle(f.Name(), agent, key, nil)
	f.sessions[key] = f.held(project, h)
	return h
}

// Exit makes project's agent's session one whose process exited with
// status, its pane kept, as tmux's remain-on-exit keeps a crashed one.
func (f *Launcher) Exit(project, agent string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := spec.SessionName(project, agent)
	if s, ok := f.sessions[key]; ok {
		s.exit = &status
		f.sessions[key] = s
	}
}

// ServerGone drops every session f holds, as a tmux server that went away
// takes its sessions with it: nothing is listed, and nothing is dead.
func (f *Launcher) ServerGone() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.sessions)
}

// Provide records "provide <agent>" and answers as a launcher that makes
// its own folder would, when the test gave it Caps.Workspace.
func (f *Launcher) Provide(_ context.Context, w ws.Workspace) (ws.Provided, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "provide "+w.Agent)
	if err := f.Fail["provide"]; err != nil {
		return ws.Provided{}, err
	}
	w = ws.Resolve(w, "")
	return ws.Provided{Dir: w.Dir, Branch: w.Branch, Made: true}, nil
}

// Gone makes project's agent's session end with nothing left to list, as a
// terminal that goes with its process does.
func (f *Launcher) Gone(project, agent string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, spec.SessionName(project, agent))
}
