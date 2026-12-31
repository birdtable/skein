// Package read fills the view's contract from what exists on
// the machine today: Claude's session records and transcripts, the process
// table, git, the project registry and the account switcher. It reads and
// never writes: no file of Claude's, of cswap's or of a worktree's, and no
// session is started, signalled or messaged. Whatever it could not read is
// null with the reason in the shape's unread list, never 0 and never a
// guess.
package read

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	api "github.com/birdtable/skein/internal/app/query/shape"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Terminals reads each terminal's title by the session name it shows, as
// cmd/skein's wire hands it in, so this package names no launcher.
var Terminals func(context.Context) (map[string]string, error)

// ErrClosed is why a transcript was not read: the reader was closed.
var ErrClosed = errors.New("skein is shutting down")

func (r *Reader) isClosed() bool {
	r.bg.Lock()
	defer r.bg.Unlock()
	return r.closed
}

// Close stops the reader reading: no transcript is started after it, and it
// returns once the ones under way are read, each a single parse in the
// cache. Nothing the reader started outlives it.
func (r *Reader) Close() {
	r.bg.Lock()
	r.closed = true
	r.bg.Unlock()
	r.live.Wait()
}

// Config is where the readers look, and the machine they stand in for. The
// tests fill it with fixtures; Default fills it from the environment.
type Config struct {
	// ClaudeDir is Claude's config folder: its sessions/ and projects/.
	ClaudeDir string
	// Homes are every Claude config home on the machine, by label:
	// their projects/ are read for transcripts and their accounts named.
	// Nil is ClaudeDir alone.
	Homes []spec.ConfigHome
	// FindHomes, where it is set, is asked for the homes in Homes's place
	// on every request, so a home made while the view runs is read (a
	// HomeFinder's, homes.go).
	FindHomes func() []spec.ConfigHome
	// Sessions is the session list across Homes, Claude's own list first
	// (the reader's Lister, cached and shared by every request). Nil reads
	// ClaudeDir's record files alone.
	Sessions func(context.Context) spec.SessionListing
	// Terminals is the title of each Superset terminal by the session name
	// it shows, for the OUTSIDE list; it is asked only when a session
	// outside the fleet is named, and behind a cache. Nil, or an error, adds
	// no description.
	Terminals func(context.Context) (map[string]string, error)
	// CswapDir is the account switcher's folder, and ClaudeHome the config
	// home it rewrites the login of.
	CswapDir, ClaudeHome string
	// ReadAccounts reads the switcher at CswapDir, and Binding an agent's
	// binding.
	ReadAccounts func(dir string) (spec.SwitcherSight, error)
	Binding      spec.BindingRead
	// Dirs is skein's folders, as the command read them once at its start:
	// the state folder, for the spool, the bindings and the index, and the
	// home, for ~.
	Dirs paths.Dirs
	// MachineFile is machine.toml, and MachineView its reader, the machine
	// file's (Host.MachineView). Nil reads no machine.toml, and says so.
	MachineFile string
	MachineView func(path string) (spec.MachineFileView, error)
	// Store is where each fleet's record, which its worker feeds through
	// skein-engine, stopped reading a transcript (FactsStore): the view
	// reads on from there and writes none of it. Nil parses every
	// transcript from its start, as a reader did before it. Owners is
	// whose each session listed is.
	Store  spec.TranscriptStore
	Owners *SessionOwners
	// Observe is observe's gathering and derivation, which the wiring
	// hands in (observe.Port): every agent's state is its Derive's. A
	// reader asked for a project's agents with none panics.
	Observe Observer
	// LastHooks is a project's last hook events in skein-engine's rows,
	// the one place the view reads them; nil reads none.
	LastHooks func(project string) observed.HookRows
	// Notices is a project's notices to the operator that do not get
	// through, spec.FailingOf's reading of the Engine's rows: nil while
	// they do, and why the rows were not read where they were not. A nil
	// Notices reads none.
	Notices func(ctx context.Context, project string) (*spec.NoticesFailing, error)
	// Shown is what skein-engine holds of a project's agents for a screen,
	// the one place a live context comes from: the fleet's round reads it,
	// for status and for this row. Nil, or an error, leaves each unread.
	Shown func(ctx context.Context, project string) ([]spec.AgentShown, error)
	// HeldStarts are a project's starts skein-engine holds for this machine,
	// as status reads them; a hold for the fleet's own limits is the
	// ledger's. A nil HeldStarts reads none, and an error is said unread.
	HeldStarts func(ctx context.Context, project string) ([]spec.HostQueued, error)
	// LastRound is when a fleet's last round ended, and how old it may be
	// before a pane its row says runs is not known to: status's own. Nil, or
	// an error, leaves such a pane unread.
	LastRound func(f *formation.Formation) (observed.Round, error)
	// Stalled is the machine's heavy-job slots at now, every holder's: the
	// runs that read stalled (jobs.Stalled, never judged again here), the
	// holders that could not be read, and why the slots were not read, ""
	// when they were. A nil Stalled reads none.
	Stalled func(now time.Time) ([]spec.StalledSlot, []spec.UnreadSlot, string)
	// ReadBudget is how long an answer waits for transcripts to be read,
	// 0 for as long as they take. Past it a transcript still parsing is
	// left to finish in the cache and its agent's part of the answer is
	// unread.
	ReadBudget time.Duration
	// Projects is what the view serves: the registry's, and the project the
	// command found when it is not registered.
	Projects func() ([]spec.OpenedProject[*formation.Formation], error)

	Now       func() time.Time
	Procs     func() (spec.ProcTable, error)
	Footprint func(pid int) (int64, error)
	// ProcStart is when a process started, from the start text the table
	// gives (spec.Proc.Start): false for a text it can't read.
	ProcStart func(start string) (time.Time, bool)
	Git       func(ctx context.Context, dir string) (spec.Worktree, error)
	// Untrusted is the repository root of dir that no config home trusts,
	// "" when one does or it can't be told (the reader's Untrusted). Nil
	// asks nothing.
	Untrusted func(ctx context.Context, dir string) string
	Machine   func() spec.MachineInfo
	// Phase is a project's phase now. Nil reads none, and says so.
	Phase func(ctx context.Context, f *formation.Formation) spec.PhaseSight

	// ProcTTL and GitTTL are how long one sample of the process table and
	// one worktree's status answer for: a page polling every second costs
	// one ps, not one per request.
	ProcTTL, GitTTL time.Duration
	// HomeGitTTL is how long a worktree's status answers for the home, which
	// reads it only for a stopped agent's dirty and unpushed counts: on a
	// machine that scans every process started, git across every project's
	// worktrees was most of /api/v1/projects.
	HomeGitTTL time.Duration
}

// Host is what the view reads of this machine through the Host's adapters:
// the OS's figures, the process table and git. Each is set in Wired by the
// file of cmd/skein that wires its adapter, so this package imports no Host
// code.
type Host struct {
	// Machine is the machine now, its disk read at the state folder.
	Machine   func(state string) spec.MachineInfo
	Procs     func() (spec.ProcTable, error)
	Alive     spec.Liveness
	Footprint func(pid int) (int64, error)
	ProcStart func(start string) (time.Time, bool)
	Git       func(ctx context.Context, dir string) (spec.Worktree, error)
	// Branches reads a clone's default branch, which the trust check
	// asks for a worktree's repository.
	Branches spec.Git
}

// Wired is this machine's readers, as cmd/skein wires them; Default refuses
// one left unset, naming it.
var Wired Host //nolint:gochecknoglobals // the binary's wiring, as FactRows

// unwired names each reader of h left unset.
func (h Host) unwired() []string {
	var out []string
	for name, set := range map[string]bool{"the machine": h.Machine != nil,
		"the process table": h.Procs != nil && h.Alive != nil && h.Footprint != nil && h.ProcStart != nil, "git": h.Git != nil && h.Branches != nil} {
		if !set {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// MachineFiles is machine.toml as the view's caller hands it: where it is
// under skein's folders, and its reader, the machine file's.
type MachineFiles struct {
	Path func(d paths.Dirs) (string, error)
	Read func(path string) (spec.MachineFileView, error)
}

// Default is the machine's own, under d, skein's folders as the command
// read them: CLAUDE_CONFIG_DIR or ~/.claude, cswap's folder, skein's state
// folder, machine.toml as machineFiles has it, and the registry, with the Host's
// readers Wired holds.
func Default(d paths.Dirs, machineFiles MachineFiles) (Config, error) {
	if d.Home == "" || d.State == "" {
		return Config{}, errNoDirs
	}
	h := Wired
	missing := h.unwired()
	if machineFiles.Path == nil || machineFiles.Read == nil {
		missing = append(missing, "machine.toml")
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("the readers of %s: %w", strings.Join(missing, ", "), spec.ErrNotRegistered)
	}
	claude := os.Getenv("CLAUDE_CONFIG_DIR") //nolint:forbidigo // the runtime's own variable, as on main (the line only takes the run's Dirs)
	if claude == "" {
		claude = filepath.Join(d.Home, ".claude")
	}
	accts, err := spec.WiredViewAccounts()
	if err != nil {
		return Config{}, err
	}
	binding, err := spec.WiredBindingRead()
	if err != nil {
		return Config{}, err
	}
	cswap, err := accts.Dir()
	if err != nil {
		return Config{}, err
	}
	mf, err := machineFiles.Path(d)
	if err != nil {
		return Config{}, err
	}
	files, err := spec.WiredSessionFiles()
	if err != nil {
		return Config{}, err
	}
	def, err := files.EnvHome(d.Home)
	if err != nil {
		return Config{}, err
	}
	projects, err := spec.WiredProjectOpener[*formation.Formation]()
	if err != nil {
		return Config{}, err
	}
	phase, err := spec.WiredPhaseSeer[*formation.Formation]()
	if err != nil {
		return Config{}, err
	}
	owners := NewSessionOwners()
	var store spec.TranscriptStore
	if FactRows != nil {
		rd, err := spec.WiredTranscripts()
		if err != nil {
			return Config{}, err
		}
		open := func() ([]spec.OpenedProject[*formation.Formation], error) { return projects(d) }
		store = NewFactsStore(FactRows(d.State), fleetsOf(open, time.Now), Machine(),
			spec.FactRead{Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()})
	}
	finder := &HomeFinder{TTL: HomesTTL, Now: time.Now, Find: func() []spec.ConfigHome {
		var extra []spec.ExtraHome
		if v, err := machineFiles.Read(mf); err == nil {
			extra = v.Homes
		}
		return accts.Homes(d, cswap, extra, def)
	}}
	homes := func() []spec.Home { h, _ := files.HomesOf(finder.Homes()); return h }
	list := files.Lister(h.Alive, homes, 2*time.Second)
	sessions := func(ctx context.Context) spec.SessionListing {
		_, unreadHomes := files.HomesOf(finder.Homes())
		l := list(ctx)
		l.Unread = append(append([]string(nil), unreadHomes...), l.Unread...)
		return l
	}
	return Config{ClaudeDir: claude, FindHomes: finder.Homes, Sessions: sessions, Terminals: Terminals, ReadAccounts: accts.Read, Binding: binding, CswapDir: cswap, ClaudeHome: filepath.Join(d.Home, ".claude"), Dirs: d,
		MachineFile: mf, MachineView: machineFiles.Read, Store: store, Owners: owners, ReadBudget: ReadBudget, Projects: func() ([]spec.OpenedProject[*formation.Formation], error) { return projects(d) }, Now: time.Now, Procs: h.Procs, Footprint: h.Footprint,
		ProcStart: h.ProcStart, Git: h.Git, Machine: func() spec.MachineInfo { return h.Machine(d.State) }, Phase: func(ctx context.Context, f *formation.Formation) spec.PhaseSight { return phase(ctx, d, f) }, ProcTTL: 2 * time.Second, GitTTL: 5 * time.Second, HomeGitTTL: 30 * time.Second,
		Untrusted: func(ctx context.Context, dir string) string {
			return files.Untrusted(ctx, h.Branches, homes(), dir)
		}}, nil
}

// FactRows is where a fleet's record holds each transcript, read through
// skein-engine's socket under the state folder, which cmd/skein registers;
// nil keeps no transcript between processes, and each is read from its
// start. The view only reads it: the fleet's worker feeds it.
var FactRows func(state string) spec.FactHolds //nolint:gochecknoglobals // the binary's wiring, as cmd.EngineReads

// Machine is this machine's name, as the hook's events spell it, which
// cmd/skein registers beside FactRows; a transcript the store reads with no
// machine of its own is taken to be this one's.
var Machine = func() string { return "local" } //nolint:gochecknoglobals // the binary's wiring, as FactRows

// fleetsTTL is how long the store's fleets are read once for.
const fleetsTTL = 30 * time.Second

// fleetsOf is the names of the projects open lists, read again once
// fleetsTTL has passed: the fleets a file's record may be in.
func fleetsOf(open func() ([]spec.OpenedProject[*formation.Formation], error), now func() time.Time) func() []string {
	var mu sync.Mutex
	var names []string
	var read time.Time
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		if t := now(); read.IsZero() || t.Sub(read) >= fleetsTTL {
			ps, err := open()
			if err == nil {
				names, read = names[:0], t
				for _, p := range ps {
					names = append(names, p.Name)
				}
			}
		}
		return slices.Clone(names)
	}
}

// ReadBudget is Default's: the first answer on a cold machine is under a
// second, whatever the transcripts cost.
const ReadBudget = 800 * time.Millisecond

// errNoDirs is Default handed folders that were not read: no home, or no
// state folder.
var errNoDirs = errors.New("skein's folders are not known: the home folder could not be read")

// claudeDirs are the config homes whose projects/ hold transcripts: every
// home that reads, and ClaudeDir.
func (c Config) claudeDirs() []string {
	out := []string{c.ClaudeDir}
	for _, h := range c.homes() {
		if h.Err == nil && h.Dir != "" && !slices.Contains(out, h.Dir) {
			out = append(out, h.Dir)
		}
	}
	return out
}

// dirs is skein's folders as the view is configured with them: its state
// folder, which holds every store it reads.
func (r *Reader) dirs() paths.Dirs { return r.cfg.Dirs }

// A Reader answers the view's routes. One is shared by every request; its
// caches are safe to use from many at once.
type Reader struct {
	cfg Config
	tx  spec.TranscriptCache

	// bg guards closed; live counts the goroutines reading transcripts for
	// a request, which Close waits for.
	bg     sync.Mutex
	closed bool
	live   sync.WaitGroup

	mu      sync.Mutex
	procAt  time.Time
	procs   spec.ProcTable
	procErr error
	git     capped[gitEntry]
	gitOne  singleflight.Group
	trust   capped[trustEntry]
	phases  capped[phaseEntry]
	// served0 is the last read of the served projects, and servedKey the
	// stat it was read at: what the live update asks again (servedNow).
	served0   *servedRead
	servedKey string
}

type trustEntry struct {
	at   time.Time
	root string
}

type phaseEntry struct {
	at time.Time
	r  spec.PhaseSight
	// good is the last reading that read, and goodAt when: a read that
	// fails after one keeps it, with its age
	good   *spec.PhaseSight
	goodAt time.Time
}

type gitEntry struct {
	at   time.Time
	down bool // its agent was down when it was read
	st   spec.Worktree
	err  error
}

// answers is whether e, read less than ttl before now, answers for an agent
// that is down or not. One read while it ran does not once it is down: the
// agent may have committed since.
func (e gitEntry) answers(now time.Time, down bool, ttl time.Duration) bool {
	return e.down == down && now.Sub(e.at) < ttl
}

// New is a reader over cfg.
func New(cfg Config) *Reader {
	return &Reader{cfg: cfg, tx: &wiredCache{store: cfg.Store}, git: newCapped[gitEntry](gitLimit), trust: newCapped[trustEntry](trustLimit),
		phases: newCapped[phaseEntry](phasesLimit)}
}

// Config is what the reader was made with.
func (r *Reader) Config() Config { return r.cfg }

func (r *Reader) table() (spec.ProcTable, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.cfg.Now()
	if r.procs != nil || r.procErr != nil {
		if now.Sub(r.procAt) < r.cfg.ProcTTL {
			return r.procs, r.procErr
		}
	}
	r.procs, r.procErr = r.cfg.Procs()
	r.procAt = now
	return r.procs, r.procErr
}

// quickGit bounds one worktree status read for an answer, as a caller that
// must answer fast bounds it (the worktree reader's Quick): a stalled disk
// must not hang the page.
const quickGit = 3 * time.Second

// worktree is dir's status, read again when the one kept is older than
// ttl, or was read before its agent went down or came up. A request that asks
// while it is read waits for that read and never starts its own.
func (r *Reader) worktree(ctx context.Context, dir string, down bool, ttl time.Duration) (spec.Worktree, error) {
	r.mu.Lock()
	e, ok := r.git.get(dir)
	now := r.cfg.Now()
	r.mu.Unlock()
	if ok && e.answers(now, down, ttl) {
		return e.st, e.err
	}
	ch := r.gitOne.DoChan(fmt.Sprintf("%s down=%t", dir, down), func() (any, error) {
		// a read that ended between the look above and this one answers
		r.mu.Lock()
		kept, ok := r.git.get(dir)
		r.mu.Unlock()
		if ok && kept.answers(r.cfg.Now(), down, ttl) {
			return kept, nil
		}
		quick, cancel := context.WithTimeout(context.WithoutCancel(ctx), quickGit)
		st, err := r.cfg.Git(quick, dir)
		cancel()
		e := gitEntry{at: now, down: down, st: st, err: err}
		r.mu.Lock()
		r.git.put(dir, e)
		r.mu.Unlock()
		return e, nil
	})
	select {
	case res := <-ch:
		e, _ := res.Val.(gitEntry) // the flight returns nothing else
		return e.st, e.err
	case <-ctx.Done():
		return spec.Worktree{}, ctx.Err()
	}
}

// untrusted is cfg.Untrusted's answer for dir, kept for HomeGitTTL: it runs
// git and reads every config home's .claude.json, once per stopped agent on
// every poll before it was kept.
func (r *Reader) untrusted(ctx context.Context, dir string) string {
	r.mu.Lock()
	e, ok := r.trust.get(dir)
	now := r.cfg.Now()
	r.mu.Unlock()
	if ok && now.Sub(e.at) < r.cfg.HomeGitTTL {
		return e.root
	}
	root := r.cfg.Untrusted(ctx, dir)
	if ctx.Err() != nil {
		return root
	}
	r.mu.Lock()
	r.trust.put(dir, trustEntry{at: now, root: root})
	r.mu.Unlock()
	return root
}

// phase is f's reading, which answers for GitTTL: a page polling every
// second costs one git show, not one per request. A read that fails after
// one that read answers with the last good one and when it was read, the
// failure beside it: a timed-out git show is no reason to blank a
// phase the view has.
func (r *Reader) phase(ctx context.Context, f *formation.Formation) (spec.PhaseSight, time.Time, error) {
	r.mu.Lock()
	e, ok := r.phases.get(f.Project)
	now := r.cfg.Now()
	r.mu.Unlock()
	if !ok || now.Sub(e.at) >= r.cfg.GitTTL {
		rd := r.cfg.Phase(ctx, f)
		e = phaseEntry{at: now, r: rd, good: e.good, goodAt: e.goodAt}
		if rd.Err == nil {
			e.good, e.goodAt = &rd, now
		}
		r.mu.Lock()
		r.phases.put(f.Project, e)
		r.mu.Unlock()
	}
	if e.r.Err != nil && e.good != nil {
		return *e.good, e.goodAt, e.r.Err
	}
	return e.r, time.Time{}, nil
}

// world is what one request reads once and every project in it shares: the
// records, the process table, the accounts.
type world struct {
	r          *Reader
	ctx        context.Context
	now        time.Time
	sessions   string
	records    []spec.SessionRead
	recordsErr error
	// listUnread is what the session list could not read, home by home,
	// and listed whether any reading came from Claude's own list.
	listUnread []string
	listed     bool
	table      spec.ProcTable
	tableErr   error
	accts      spec.SwitcherSight
	acctsErr   error
	projects   []spec.OpenedProject[*formation.Formation]
	projErr    error
	foot       map[int]*int64

	// slots is Config.Stalled's answer, asked once per request.
	slotsOnce sync.Once
	slots     slotsRead

	// titles is Config.Terminals' answer, asked once per request.
	titlesOnce sync.Once
	titles     map[string]string
}

// terminalTitle is the Superset terminal title of the session called name,
// "" when none is known or Superset could not be asked.
func (w *world) terminalTitle(name string) string {
	w.titlesOnce.Do(func() {
		if w.r != nil && w.r.cfg.Terminals != nil {
			w.titles, _ = w.r.cfg.Terminals(w.ctx) //nolint:errcheck // unread adds no description
		}
	})
	return w.titles[name]
}

func (r *Reader) world(ctx context.Context) *world {
	w := &world{r: r, ctx: ctx, now: r.cfg.Now().UTC(), sessions: filepath.Join(r.cfg.ClaudeDir, "sessions"), foot: map[int]*int64{}}
	end := span(ctx, "records")
	if r.cfg.Sessions != nil {
		l := r.cfg.Sessions(ctx)
		w.records, w.listUnread = l.Reads, l.Unread
		for _, rd := range l.Reads {
			w.listed = w.listed || rd.Source == spec.SourceList
		}
	} else {
		w.records, w.recordsErr = readRecords(ctx, w.sessions)
	}
	end()
	end = span(ctx, "proc")
	w.table, w.tableErr = r.table()
	end()
	end = span(ctx, "accounts")
	w.accts, w.acctsErr = r.cfg.ReadAccounts(r.cfg.CswapDir)
	end()
	if r.cfg.Projects != nil {
		w.projects, w.projErr = r.cfg.Projects()
	}
	return w
}

// anyRecord is whether a reading came from a record file.
func (w *world) anyRecord() bool {
	for _, rd := range w.records {
		if rd.Source == spec.SourceRecord {
			return true
		}
	}
	return false
}

// footprint is pid's, read once per request.
func (w *world) footprint(pid int) *int64 {
	if v, ok := w.foot[pid]; ok {
		return v
	}
	var out *int64
	if w.r.cfg.Footprint != nil {
		if b, err := w.r.cfg.Footprint(pid); err == nil {
			out = &b
		}
	}
	w.foot[pid] = out
	return out
}

// project is the served project called name.
func (w *world) project(name string) (spec.OpenedProject[*formation.Formation], bool) {
	for _, p := range w.projects {
		if p.Name == name {
			return p, true
		}
	}
	return spec.OpenedProject[*formation.Formation]{}, false
}

// alive is whether a record's process still runs, from the one table.
func (w *world) alive(rd spec.SessionRead) spec.Tri {
	if rd.Err != nil {
		return spec.Unread
	}
	return w.runs(rd.Record.PID, rd.Record.ProcStart)
}

// runs is whether the process pid that started at start still runs, from the
// one table.
func (w *world) runs(pid int, start string) spec.Tri {
	if w.tableErr != nil {
		return spec.Unread
	}
	if w.table.Alive(pid, start) {
		return spec.Yes
	}
	return spec.No
}

// ProjectDir is the folder Claude keeps a working folder's transcripts in
// (the reader's Dir), "" with no reader wired: a folder that does not list.
func ProjectDir(claudeDir, cwd string) string {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return ""
	}
	return rd.Dir(claudeDir, cwd)
}

// transcripts are the files of every folder in dirs, as the wired
// transcript reader lists them (spec.TranscriptReader.List): the sessions'
// own and, apart, each one's subagents, a folder that will not list the
// error.
func transcripts(dirs []string) (main, subs []spec.TranscriptEntry, err error) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return nil, nil, err
	}
	return rd.List(dirs)
}

// cleanup is cleanupPeriodDays from Claude's user settings, read-only: how
// far back transcripts reach. 30 is Claude's default. It reads the
// settings of each home in dirs, the agent's own, and gives the
// longest; with none it reads ClaudeDir.
func (r *Reader) cleanup(dirs ...string) int {
	if len(dirs) == 0 {
		dirs = []string{r.cfg.ClaudeDir}
	}
	days := 0
	for _, d := range dirs {
		days = max(days, cleanupDays(d))
	}
	return days
}

// cleanupDays is cleanupPeriodDays in the settings of the home at dir, as
// the wired transcript reader reads it, Claude's 30 where none is wired.
func cleanupDays(dir string) int {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return 30
	}
	return rd.CleanupDays(dir)
}

// agentHome is the folder of the home agent's session runs in, by the label
// its binding holds, nil where the binding names none or the view does not
// know the home: its caller then reads ClaudeDir.
func (r *Reader) agentHome(ctx context.Context, project, agent string) []string {
	b, err := r.cfg.Binding(ctx, r.dirs(), project, agent)
	if err != nil || b.Home == "" {
		return nil
	}
	for _, h := range r.cfg.homes() {
		if h.Label == b.Home && h.Err == nil {
			return []string{h.Dir}
		}
	}
	return nil
}

// hookDays is how far back a session's last hook event is read: the day
// before, for a session that runs over midnight.
const hookDays = 24 * time.Hour

// hooks are the last hook events of project's matched sessions, from
// skein-engine's rows, with why they could not be read.
func (w *world) hooks(project string, found map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
	return w.r.cfg.Observe.RowHooks(w.ctx, w.hookRows(project), w.now.Add(-hookDays), w.r.cfg.Observe.SessionsOf(found))
}

// hookRows reads project's hook events, nil where none are read.
func (w *world) hookRows(project string) observed.HookRows {
	if w.r.cfg.LastHooks == nil {
		return nil
	}
	return w.r.cfg.LastHooks(project)
}

// agentDirs are the folders a declared agent's transcripts can be in,
// under every config home the view reads (transcriptDirs).
func (w *world) agentDirs(dir string, b *spec.Binding) []string {
	return transcriptDirs(w.r.cfg.claudeDirs(), dir, b)
}

// unread is one api.Unread.
func unread(what string, src api.Source, why string) api.Unread {
	return api.Unread{What: what, Source: src, Why: why}
}

// formationOf is p's roster, for a project whose file reads: a registered
// one, or the one the command found and the registry does not hold yet.
func formationOf(p spec.OpenedProject[*formation.Formation]) *formation.Formation {
	if p.Status == spec.ProjectOK || p.Status == spec.ProjectUnregistered {
		return p.Formation
	}
	return nil
}
