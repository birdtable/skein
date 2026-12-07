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
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/factfeed"
	"github.com/birdtable/skein/internal/app/observe"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/index"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"

	"golang.org/x/sync/singleflight"
)

// Terminals reads each terminal's title by the session name it shows, as
// cmd/skein's wire hands it in, so this package names no launcher.
var Terminals func(context.Context) (map[string]string, error)

// ErrClosed is why a transcript was not read: the reader was closed.
var ErrClosed = errors.New("the view is shutting down")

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
	// home, for ~ (#3455).
	Dirs paths.Dirs
	// MachineFile is machine.toml.
	MachineFile string
	// Store keeps what the transcripts said between processes: each
	// fleet's record, through skein-engine. Nil parses every transcript
	// from its start, as a reader did before it. Sweep, with it, retires
	// the files a whole listing of the folders no longer holds, and Owners
	// is whose each session listed is, which the store asks.
	Store  spec.TranscriptStore
	Owners *SessionOwners
	// Feed is where the ledger, the run logs and the spools are fed behind
	// the answers, the index; nil feeds none. IndexErr says why Default
	// left it nil.
	Feed spec.TranscriptStore
	// Hooks reads each session's last hook event from the index, which
	// feedSpools feeds behind the answers; its zero value reads
	// none, and the list and the records decide.
	Hooks observe.HookIndex
	// LastHooks is a project's last hook events in skein-engine's rows,
	// read beside Hooks; nil reads none.
	LastHooks func(project string) observe.HookRows
	// RunLogs opens a project's run logs for the index; nil feeds none.
	RunLogs func(*formation.Formation, formation.RunLog) (spec.RunLogFeed, error)
	Sweep   func(seen []transcriptfact.FileID, under []string)
	// ReadBudget is how long an answer waits for transcripts to be read,
	// 0 for as long as they take. Past it a transcript still parsing is
	// left to finish in the cache and its agent's part of the answer is
	// unread.
	ReadBudget time.Duration
	IndexErr   error
	// Projects is what the view serves: the registry's, and the project the
	// command found when it is not registered.
	Projects func() ([]spec.OpenedProject[*formation.Formation], error)

	Now       func() time.Time
	Procs     func() (proc.Table, error)
	Footprint func(pid int) (int64, error)
	Git       func(ctx context.Context, dir string) (gitread.State, error)
	// Untrusted is the repository root of dir that no config home trusts,
	// "" when one does or it can't be told (the reader's Untrusted). Nil
	// asks nothing.
	Untrusted func(ctx context.Context, dir string) string
	Machine   func() machine.Info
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

// Default is the machine's own, under d, skein's folders as the command
// read them: CLAUDE_CONFIG_DIR or ~/.claude, cswap's folder, skein's state
// folder, machine.toml, and the registry.
func Default(d paths.Dirs) (Config, error) {
	if d.Home == "" || d.State == "" {
		return Config{}, errNoDirs
	}
	claude := os.Getenv("CLAUDE_CONFIG_DIR") //nolint:forbidigo // the runtime's own variable, as on main (#3455: the line only takes the run's Dirs)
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
	mf, err := machine.ConfigPath(d)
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
	runLogs, err := spec.WiredRunLogOpener[*formation.Formation, formation.RunLog]()
	if err != nil {
		return Config{}, err
	}
	var feed spec.TranscriptStore
	var hooks observe.HookIndex
	x, ixErr := openIndex(d)
	if ixErr == nil {
		feed = x.Feeder()
		hooks = observe.HookIndex{Held: x.Feeder(), Latest: HookLatest(x.Read()), LatestAt: HookLatestAt(x.Read())}
	}
	owners := NewSessionOwners()
	var store spec.TranscriptStore
	var sweep func([]transcriptfact.FileID, []string)
	if FactRows != nil {
		rd, err := spec.WiredTranscripts()
		if err != nil {
			return Config{}, err
		}
		open := func() ([]spec.OpenedProject[*formation.Formation], error) { return projects(d) }
		f := factfeed.New(context.Background(), factfeed.Options{Rows: FactRows(d.State), Fleets: fleetsOf(open, time.Now), //nolint:forbidigo // the view's store outlives every answer
			Resolve: owners.Resolve, Machine: spool.LocalMachine(),
			Read: spec.FactRead{Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()}})
		store, sweep = f, f.Sweep
	}
	finder := &HomeFinder{TTL: HomesTTL, Now: time.Now, Find: func() []spec.ConfigHome {
		var extra []spec.ExtraHome
		if cfg, err := machine.ReadConfig(mf); err == nil {
			for _, h := range cfg.Accounts.Homes {
				extra = append(extra, spec.ExtraHome{Label: h.Label, Dir: h.Dir, Account: h.Account})
			}
		}
		return accts.Homes(d, cswap, extra, def)
	}}
	homes := func() []spec.Home { h, _ := files.HomesOf(finder.Homes()); return h }
	list := files.Lister(proc.Alive, homes, 2*time.Second)
	sessions := func(ctx context.Context) spec.SessionListing {
		_, unreadHomes := files.HomesOf(finder.Homes())
		l := list(ctx)
		l.Unread = append(append([]string(nil), unreadHomes...), l.Unread...)
		return l
	}
	return Config{ClaudeDir: claude, FindHomes: finder.Homes, Sessions: sessions, Terminals: Terminals, ReadAccounts: accts.Read, Binding: binding, CswapDir: cswap, ClaudeHome: filepath.Join(d.Home, ".claude"), Dirs: d,
		MachineFile: mf, Store: store, Owners: owners, Feed: feed, Hooks: hooks, RunLogs: func(f *formation.Formation, at formation.RunLog) (spec.RunLogFeed, error) { return runLogs(d, f, at) }, Sweep: sweep, ReadBudget: ReadBudget, IndexErr: ixErr, Projects: func() ([]spec.OpenedProject[*formation.Formation], error) { return projects(d) }, Now: time.Now, Procs: proc.ReadTable, Footprint: proc.Footprint,
		Git: gitread.Read, Machine: func() machine.Info { return machine.Read(d.State) }, Phase: func(ctx context.Context, f *formation.Formation) spec.PhaseSight { return phase(ctx, d, f) }, ProcTTL: 2 * time.Second, GitTTL: 5 * time.Second, HomeGitTTL: 30 * time.Second,
		Untrusted: func(ctx context.Context, dir string) string {
			return files.Untrusted(ctx, gitread.DefaultBranch{}, homes(), dir)
		}}, nil
}

// FactRows is a fleet's facts through skein-engine's socket under the state
// folder, which cmd/skein registers; nil keeps no transcript between
// processes, and each is read from its start.
var FactRows func(state string) spec.FactRows //nolint:gochecknoglobals // the binary's wiring, as cmd.EngineReads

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

// openIndex is the machine's index under dirs' state folder, opened once per
// process: the first call's dirs are the ones, as Default reads them once.
var openIndex = onceIndex(func(dirs paths.Dirs) (*index.Index, error) { //nolint:gochecknoglobals // one index per process
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return nil, err
	}
	d, err := index.Dir(dirs)
	if err != nil {
		return nil, err
	}
	return index.Open(context.Background(), d, index.Options{Pool: 2, Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()})
})

// onceIndex is open, called once per process with its first caller's Dirs.
func onceIndex(open func(paths.Dirs) (*index.Index, error)) func(paths.Dirs) (*index.Index, error) {
	var once sync.Once
	var x *index.Index
	var err error
	return func(d paths.Dirs) (*index.Index, error) {
		once.Do(func() { x, err = open(d) })
		return x, err
	}
}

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
// folder, which holds every store it reads (#3455).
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
	procs   proc.Table
	procErr error
	git     capped[gitEntry]
	gitOne  singleflight.Group
	trust   capped[trustEntry]
	phases  capped[phaseEntry]
	// served0 is the last read of the served projects, and servedKey the
	// stat it was read at: what the live update asks again (servedNow).
	served0   *servedRead
	servedKey string
	// fedLogs is when each place's run logs were last handed to the index.
	fedLogs capped[time.Time]
	// feedingSpools is whether a feed of the spools is under way.
	feedingSpools bool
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
	at  time.Time
	st  gitread.State
	err error
}

// New is a reader over cfg.
func New(cfg Config) *Reader {
	return &Reader{cfg: cfg, tx: &wiredCache{store: cfg.Store}, git: newCapped[gitEntry](gitLimit), trust: newCapped[trustEntry](trustLimit),
		phases: newCapped[phaseEntry](phasesLimit), fedLogs: newCapped[time.Time](fedLogsLimit)}
}

// Config is what the reader was made with.
func (r *Reader) Config() Config { return r.cfg }

func (r *Reader) table() (proc.Table, error) {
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

// worktree is dir's status, read again when the one kept is older than
// ttl. A request that asks while it is read waits for that read and never
// starts its own.
func (r *Reader) worktree(ctx context.Context, dir string, ttl time.Duration) (gitread.State, error) {
	r.mu.Lock()
	e, ok := r.git.get(dir)
	now := r.cfg.Now()
	r.mu.Unlock()
	if ok && now.Sub(e.at) < ttl {
		return e.st, e.err
	}
	ch := r.gitOne.DoChan(dir, func() (any, error) {
		// a read that ended between the look above and this one answers
		r.mu.Lock()
		kept, ok := r.git.get(dir)
		r.mu.Unlock()
		if ok && r.cfg.Now().Sub(kept.at) < ttl {
			return kept, nil
		}
		quick, cancel := context.WithTimeout(context.WithoutCancel(ctx), gitread.Quick)
		st, err := r.cfg.Git(quick, dir)
		cancel()
		e := gitEntry{at: now, st: st, err: err}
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
		return gitread.State{}, ctx.Err()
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
	table      proc.Table
	tableErr   error
	accts      spec.SwitcherSight
	acctsErr   error
	projects   []spec.OpenedProject[*formation.Formation]
	projErr    error
	foot       map[int]*int64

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
	if r.cfg.Feed != nil {
		// the ledger's new lines into the index: the view reads its
		// own copy below, project by project, so one the index can't take
		// costs this answer nothing
		end = span(ctx, "index")
		if path, err := ledger.Path(r.dirs()); err == nil {
			_ = ledger.Feed(ctx, r.cfg.Feed, path) //nolint:errcheck // the next answer reads it again
		}
		end()
	}
	if r.cfg.Projects != nil {
		w.projects, w.projErr = r.cfg.Projects()
	}
	r.feedSpools(w.projects)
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
	if rd.Err != nil || w.tableErr != nil {
		return spec.Unread
	}
	if w.table.Alive(rd.Record.PID, rd.Record.ProcStart) {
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

// A tfile is one transcript a folder listing found, with when it was last
// written: a file not written since a window began holds nothing in it.
type tfile struct {
	path string
	mod  time.Time
	info os.FileInfo
}

// transcripts are the files of every folder in dirs: the sessions' own and,
// apart, each one's subagents. A folder that is not there holds none;
// one that will not list is the error. Folders are one where they resolve
// to one: a config home whose projects folder links to another's lists
// its transcripts once, not twice.
func transcripts(dirs []string) (main, subs []tfile, err error) {
	seen := map[string]bool{}
	for _, d := range dirs {
		where := d
		if r, err := filepath.EvalSymlinks(d); err == nil {
			where = r
		}
		if seen[where] {
			continue
		}
		seen[where] = true
		m, s, e := listTranscripts(d)
		main, subs, err = append(main, m...), append(subs, s...), errors.Join(err, e)
	}
	byPath := func(s []tfile) func(i, j int) bool { return func(i, j int) bool { return s[i].path < s[j].path } }
	sort.Slice(main, byPath(main))
	sort.Slice(subs, byPath(subs))
	return main, subs, err
}

func listTranscripts(d string) (main, subs []tfile, err error) {
	entries, err := os.ReadDir(d)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, en := range entries {
		name := en.Name()
		if !en.IsDir() {
			if info, e := en.Info(); e == nil && strings.HasSuffix(name, ".jsonl") {
				main = append(main, tfile{filepath.Join(d, name), info.ModTime(), info})
			}
			continue
		}
		sub := filepath.Join(d, name, "subagents")
		files, e := os.ReadDir(sub)
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil {
			// listed in part: said, and the sweep skipped, so no file in
			// it is taken for one Claude swept
			err = errors.Join(err, e)
			continue
		}
		for _, f := range files {
			if info, e := f.Info(); e == nil && strings.HasSuffix(f.Name(), ".jsonl") {
				subs = append(subs, tfile{filepath.Join(sub, f.Name()), info.ModTime(), info})
			}
		}
	}
	return main, subs, err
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

// cleanupDays is cleanupPeriodDays in the settings of the home at dir.
func cleanupDays(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, "settings.json")) //nolint:gosec // Claude's own settings, read
	if err != nil {
		return 30
	}
	var s struct {
		Days *int `json:"cleanupPeriodDays"`
	}
	if json.Unmarshal(b, &s) != nil || s.Days == nil || *s.Days < 1 {
		return 30
	}
	return *s.Days
}

// agentHome is the folder of the home agent's session runs in, by the label
// its binding holds, nil where the binding names none or the view does not
// know the home: its caller then reads ClaudeDir.
func (r *Reader) agentHome(project, agent string) []string {
	b, err := r.cfg.Binding(r.dirs(), project, agent)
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

// HookLatest is r's Latest as observe.Hooks reads it: each session's last
// event of the kinds asked, and whether one of after's came later.
func HookLatest(r index.Reader) func(ctx context.Context, sessions, kinds, after []string) (map[string]*state.HookReading, error) {
	return func(ctx context.Context, sessions, kinds, after []string) (map[string]*state.HookReading, error) {
		ls, err := r.Latest(ctx, index.LatestQuery{Sessions: sessions, Kinds: kinds, After: after})
		if err != nil {
			return nil, err
		}
		out := make(map[string]*state.HookReading, len(ls))
		for s, l := range ls {
			out[s] = &state.HookReading{Session: s, Kind: l.Kind, Detail: l.Detail, At: l.At, ToolAfter: l.After}
		}
		return out, nil
	}
}

// HookLatestAt is r's LatestAt as observe.HooksAt reads it: each agent's
// last event of the kinds asked at or before a moment, by agent.
func HookLatestAt(r index.Reader) func(ctx context.Context, q observe.AtQuery, kinds, after []string) (map[string]*state.HookReading, error) {
	return func(ctx context.Context, q observe.AtQuery, kinds, after []string) (map[string]*state.HookReading, error) {
		ls, err := r.LatestAt(ctx, index.LatestAtQuery{Project: q.Project, Agents: q.Agents, Kinds: kinds, After: after, From: q.From, At: q.At})
		if err != nil {
			return nil, err
		}
		out := make(map[string]*state.HookReading, len(ls))
		for a, l := range ls {
			out[a] = &state.HookReading{Session: l.Session, Kind: l.Kind, Detail: l.Detail, At: l.At, ToolAfter: l.After}
		}
		return out, nil
	}
}

// hookDays is how far back the index must hold a spool to its end for its
// hook events to say a state: the day before, for a session that runs over
// midnight.
const hookDays = 24 * time.Hour

// hooks are the last hook events of project's matched sessions, from the
// index, and why none could be read.
func (w *world) hooks(project string, found map[string][]spec.SessionRead) (map[string]*state.HookReading, error) {
	sessions := observe.SessionsOf(found)
	if len(sessions) == 0 {
		return nil, nil
	}
	dir := filepath.Join(w.r.cfg.Dirs.State, project, "events")
	return observe.Hooks(w.ctx, w.hookIndex(project), []string{dir}, w.now.Add(-hookDays), sessions)
}

// hookIndex is the index as project's hook events are read from it, with
// the Engine's rows beside it.
func (w *world) hookIndex(project string) observe.HookIndex {
	x := w.r.cfg.Hooks
	if w.r.cfg.LastHooks != nil {
		x.Rows = w.r.cfg.LastHooks(project)
	}
	return x
}

// spool is the oldest day the project's spool holds, nil with no spool.
func (r *Reader) spool(project string) (*time.Time, bool) {
	dir := filepath.Join(r.cfg.Dirs.State, project, "events")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	var oldest *time.Time
	for _, e := range entries {
		day := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".gz"), ".jsonl")
		if t, err := time.Parse("2006-01-02", day); err == nil && (oldest == nil || t.Before(*oldest)) {
			oldest = &t
		}
	}
	return oldest, true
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
