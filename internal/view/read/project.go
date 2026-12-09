package read

// One project, gathered: each declared agent's record, process, transcripts
// and worktree, read once per request and shared by every shape built from
// it.

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/config"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

type project struct {
	w      *world
	f      *formation.Formation
	agents []*agent
	byName map[string]*agent
	// bySession is every bound session id and every record's, to its agent,
	// so a message addressed by session id finds its agent.
	bySession map[string]string
	// others are the session ids of the records no agent has: a session
	// started in an agent's folder that is not the agent, whose transcript
	// sits beside the agent's and is not the agent's.
	others map[string]bool
	unread []api.Unread
	// matched is the records as matched to the agents, with how many could
	// not be read and matched nobody: any of them could be an agent's.
	matched observed.Project
	// hooks are each matched session's last hook event, and hooksErr why
	// none could be read: then the list and the records decide.
	hooks    map[string]*contract.HookReading
	hooksErr error
	past     pastHooks // a past moment's, read once for every agent
	msgs     []message // joined, oldest first
	since    time.Time // transcripts last written before this are not read
	// rows is whether the view reads the hook events: skein-engine's rows,
	// as the binary wires them.
	rows bool
	// ledger is the ledger's lines for the project: what skein started and
	// closed, which says how an agent no live session speaks for ended, as
	// status reads it.
	ledger    []spec.LedgerLine
	ledgerErr error
	// stops are the agents a person's skein stop holds down (the holds table):
	// held by you, until start or up releases them.
	stops    map[string]plan.Stop
	stopsErr error
	// asleep is when each idle stand-down still held was asked
	asleep map[string]time.Time

	cfgOnce sync.Once
	cfg     *config.Tree
	cfgErr  error
}

type agent struct {
	a       formation.Agent
	dir     string
	dirErr  error
	binding *spec.Binding
	bindErr error
	records []spec.SessionRead
	rec     *spec.SessionRead // the one matched record, nil for none or several
	alive   spec.Tri

	files    []*spec.TranscriptFile // oldest first
	subs     []*spec.TranscriptFile
	listed   int    // transcripts listed, read or not
	oldest   string // the transcript last written longest ago, for history's range
	filesErr error
	current  *spec.TranscriptFile // the matched session's, or the newest

	git    *spec.Worktree
	gitErr error
}

// gather reads f's agents as w sees the machine, with the transcripts
// written since since: an older one holds nothing a shape from then on
// shows, and on a machine that checks every file opened, opening a month of
// them is most of a request. With git, it reads each agent's worktree too:
// the home and capacity show none of it, and leave it out.
func (w *world) gather(f *formation.Formation, since time.Time, git bool) *project {
	p := &project{w: w, f: f, byName: map[string]*agent{}, bySession: map[string]string{}, since: since.Add(-joinWindow)}
	p.rows = w.r.cfg.LastHooks != nil
	p.ledger, _, p.ledgerErr = readLedger(w.r.dirs(), f.Project)
	if p.ledgerErr != nil {
		p.unread = append(p.unread, unread("the run ledger", api.FromRunLog, p.ledgerErr.Error()))
	}
	p.stops, p.asleep, p.stopsErr = readStops(w.r.dirs(), f.Project)
	if p.stopsErr != nil {
		p.unread = append(p.unread, unread("the stop holds", api.FromRunLog, p.stopsErr.Error()))
	}
	members := make([]observed.Member, 0, len(f.Agents))
	for _, a := range f.Agents {
		ag := &agent{a: a, alive: spec.Unread}
		ag.dir, ag.dirErr = f.AgentDir(w.r.dirs(), a)
		p.agents = append(p.agents, ag)
		p.byName[a.Name] = ag
		members = append(members, observed.Member{Name: a.Name, Dir: ag.dir})
	}
	cands, unbound := w.r.cfg.Observe.Candidates(w.ctx, observed.BindingReader(w.r.cfg.Binding), w.r.dirs(), f.Project, members)
	for i, ag := range p.agents {
		ag.binding, ag.bindErr = cands[i].Binding, unbound[ag.a.Name]
		if b := ag.binding; b != nil && b.SessionID != "" {
			p.bySession[b.SessionID] = ag.a.Name
		}
	}
	if w.recordsErr != nil {
		p.unread = append(p.unread, unread("Claude's session records", api.FromRecord, w.recordsErr.Error()))
	}
	p.matched = w.r.cfg.Observe.Match(w.records, cands).Living(w.alive)
	p.hooks, p.hooksErr = w.hooks(f.Project, p.matched.Found)
	for _, ag := range p.agents {
		ag.records = p.matched.Found[ag.a.Name]
		for _, rd := range ag.records {
			if rd.Record.SessionID != "" {
				p.bySession[rd.Record.SessionID] = ag.a.Name
			}
		}
	}
	p.others = map[string]bool{}
	for _, rd := range p.matched.Unmatched {
		if rd.Err == nil && rd.Record.SessionID != "" && p.bySession[rd.Record.SessionID] == "" {
			p.others[rd.Record.SessionID] = true
		}
	}
	for _, ag := range p.agents {
		if len(ag.records) == 1 {
			ag.rec = &ag.records[0]
			ag.alive = w.alive(*ag.rec)
		}
	}
	end := span(w.ctx, "transcripts")
	p.readAll()
	end()
	if git {
		end = span(w.ctx, "git")
		p.readGit()
		end()
	}
	p.msgs = p.join()
	return p
}

// gitReaders is how many worktrees one request reads at once: each is a git
// that a machine's scanner checks, and one per core starved the agents.
const gitReaders = 3

// readGit reads every agent's worktree, a few at a time.
func (p *project) readGit() {
	next := make(chan *agent)
	var wg sync.WaitGroup
	for k := 0; k < gitReaders; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ag := range next {
				st, err := p.w.r.worktree(p.w.ctx, ag.dir, p.w.r.cfg.GitTTL)
				if err == nil {
					ag.git = &st
				} else {
					ag.gitErr = err
				}
			}
		}()
	}
	for _, ag := range p.agents {
		if ag.dirErr == nil {
			next <- ag
		}
	}
	close(next)
	wg.Wait()
}

// A job is one transcript to read, and whose.
type job struct {
	ag   *agent
	path string
	sub  bool
}

// readAll reads every agent's transcripts written since p.since, and each
// live session's own whatever its age, a few at a time. It waits for them
// only as long as the reader's ReadBudget: a transcript still parsing then
// is left to finish in the cache, and what its agent shows from it is
// unread, until the next request finds it read.
func (p *project) readAll() {
	var jobs []job
	for _, ag := range p.agents {
		jobs = append(jobs, p.plan(ag)...)
	}
	rd := p.w.r.start(jobs)
	var late <-chan time.Time
	if b := p.w.r.cfg.ReadBudget; b > 0 {
		t := time.NewTimer(b)
		defer t.Stop()
		late = t.C
	}
	pending := map[*agent]int{}
	expired := false
	for i, j := range jobs {
		if !expired {
			select {
			case <-rd.done[i]:
			case <-late:
				expired = true
			}
		}
		if expired {
			select {
			case <-rd.done[i]:
			default:
				pending[j.ag]++
				continue
			}
		}
		switch {
		case rd.errs[i] != nil && !j.sub:
			j.ag.filesErr = errors.Join(j.ag.filesErr, rd.errs[i])
		case rd.errs[i] != nil:
		case j.sub:
			j.ag.subs = append(j.ag.subs, rd.files[i])
		default:
			j.ag.files = append(j.ag.files, rd.files[i])
		}
	}
	for ag, n := range pending {
		ag.filesErr = errors.Join(ag.filesErr, fmt.Errorf("%d of its transcripts are still being read, and this answer did not wait for them", n))
	}
	for _, ag := range p.agents {
		p.pickCurrent(ag)
	}
}

// reads is the transcripts a request asked for, each read when its done
// channel is closed, and then its file or its error.
type reads struct {
	files []*spec.TranscriptFile
	errs  []error
	done  []chan struct{}
}

// start has the reader's workers read jobs, a few at a time, and returns at
// once. The workers are Close's to wait for: a read left running past the
// budget is one parse, finished in the cache, and nothing outlives the
// reader. Once the reader is closed every job is ErrClosed.
func (r *Reader) start(jobs []job) *reads {
	rd := &reads{files: make([]*spec.TranscriptFile, len(jobs)), errs: make([]error, len(jobs)), done: make([]chan struct{}, len(jobs))}
	for i := range rd.done {
		rd.done[i] = make(chan struct{})
	}
	r.bg.Lock()
	open := !r.closed
	if open {
		r.live.Add(readers + 1)
	}
	r.bg.Unlock()
	if !open {
		for i := range jobs {
			rd.errs[i] = ErrClosed
			close(rd.done[i])
		}
		return rd
	}
	next := make(chan int)
	for k := 0; k < readers; k++ {
		go func() {
			defer r.live.Done()
			for i := range next {
				if r.isClosed() {
					rd.errs[i] = ErrClosed
				} else {
					rd.files[i], rd.errs[i] = r.tx.Read(jobs[i].path)
				}
				close(rd.done[i])
			}
		}()
	}
	go func() {
		defer r.live.Done()
		for i := range jobs {
			next <- i
		}
		close(next)
	}()
	return rd
}

// plan lists ag's transcripts and is the ones to read: those written since
// p.since, the newest, and the live session's own.
func (p *project) plan(ag *agent) []job {
	if ag.dirErr != nil {
		ag.filesErr = ag.dirErr
		return nil
	}
	dirs := p.w.agentDirs(ag.dir, ag.binding)
	mains, subs, err := transcripts(dirs)
	for _, f := range mains {
		p.w.r.cfg.Owners.note(strings.TrimSuffix(filepath.Base(f.Path), ".jsonl"), p.f.Project, ag.a.Name)
	}
	if sweep := p.w.r.cfg.Sweep; sweep != nil && err == nil {
		end := span(p.w.ctx, "index")
		if ids, whole := fileIDs(mains, subs); whole {
			sweep(ids, dirs)
		}
		end()
	}
	mains = slices.DeleteFunc(mains, func(f spec.TranscriptEntry) bool {
		return p.others[strings.TrimSuffix(filepath.Base(f.Path), ".jsonl")]
	})
	subs = slices.DeleteFunc(subs, func(f spec.TranscriptEntry) bool { return p.others[filepath.Base(filepath.Dir(filepath.Dir(f.Path)))] })
	ag.filesErr, ag.listed = err, len(mains)
	want := ""
	if ag.rec != nil {
		want = ag.rec.Record.SessionID + ".jsonl"
	}
	newest, oldest := -1, -1
	for i, f := range mains {
		if newest < 0 || f.Mod.After(mains[newest].Mod) {
			newest = i
		}
		if oldest < 0 || f.Mod.Before(mains[oldest].Mod) {
			oldest = i
		}
	}
	if oldest >= 0 {
		ag.oldest = mains[oldest].Path
	}
	var jobs []job
	for i, f := range mains {
		if !f.Mod.Before(p.since) || i == newest || want != "" && filepath.Base(f.Path) == want {
			jobs = append(jobs, job{ag, f.Path, false})
		}
	}
	for _, f := range subs {
		if !f.Mod.Before(p.since) {
			jobs = append(jobs, job{ag, f.Path, true})
		}
	}
	return jobs
}

// readers is how many transcripts are read at once.
const readers = 8

func (p *project) pickCurrent(ag *agent) {
	sort.SliceStable(ag.files, func(i, j int) bool { return ag.files[i].First.Before(ag.files[j].First) })
	want := ""
	if ag.rec != nil {
		want = ag.rec.Record.SessionID
	} else if ag.binding != nil {
		want = ag.binding.SessionID
	}
	for _, f := range ag.files {
		if want != "" && f.SessionID == want {
			ag.current = f
		}
	}
	if ag.current == nil && len(ag.files) > 0 {
		newest := ag.files[0]
		for _, f := range ag.files {
			if f.Last.After(newest.Last) {
				newest = f
			}
		}
		ag.current = newest
	}
}

// heard is whether the hook events may say an agent of the project ran:
// the rows hold an event of its sessions. With none, or with rows that
// could not be read, an agent whose transcripts hold nothing never ran: a
// session that sends a hook event writes a transcript too.
func (p *project) heard() bool {
	return p.rows && len(p.hooks) > 0
}

// viewDrift is the view's side of each question it and status decide
// apart today (observed.Drift): each is a ticket.
func viewDrift() observed.Drift { return observed.Drift{BindingRan: true} }

// asDerived is whether ans is ag's state as Derive gave it, with no hold
// or word of the view's over it: several sessions, a binding unread with no
// session to read the state from, or no record where some were unread.
func (p *project) asDerived(ans observed.Answer, ag *agent) bool {
	return ans.Several || ag.bindErr != nil && ans.State == contract.Unknown || len(ag.records) == 0 && p.matched.Unreadable > 0
}

// derive is the agent's state now, by the Observer's Derive's order as far as skein reads it:
// the record and the process table, then the transcripts and the binding
// for an agent that never ran (the Observer's Derive). Unknown says what it could
// not read, in the view's words.
func (p *project) derive(ag *agent) contract.Derived {
	in := observed.Agent{Binding: ag.binding, BindingErr: ag.bindErr, Records: ag.records, Alive: ag.alive, HasTurn: spec.Unread, Transcripts: spec.Unread,
		Hook: p.w.r.cfg.Observe.HookOf(p.hooks, ag.records)}
	in.LedgerRead = p.ledgerErr == nil
	in.Ran, in.Clean = p.ended(ag)
	_, in.Queued = p.holding(ag)
	_, in.Held = p.stops[ag.a.Name]
	if ag.current != nil {
		in.HasTurn = spec.No
		for _, m := range ag.current.Minutes {
			if m.Turns > 0 {
				in.HasTurn = spec.Yes
				break
			}
		}
	}
	switch {
	case ag.listed > 0:
		in.Transcripts = spec.Yes
	case ag.filesErr == nil && !p.heard():
		in.Transcripts = spec.No
	}
	if p.w.r.cfg.Untrusted != nil {
		in.Untrusted = func() string { return p.w.r.untrusted(p.w.ctx, ag.dir) }
	}
	ans := p.w.r.cfg.Observe.Derive(in, p.matched, nil, viewDrift())
	if p.asDerived(ans, ag) {
		return ans.Derived
	}
	d := p.held(ag, ans.Derived)
	if d.State != contract.Unknown {
		return d
	}
	switch {
	case ag.rec != nil && ag.alive == spec.No:
		d.Why = "its last session has ended, and " + p.noEnd()
	case ag.rec != nil:
	case ag.binding != nil || ag.listed > 0:
		d.Why = "no live session, and " + p.noEnd()
	default:
		d.Why = "its transcripts could not be read"
		if ag.filesErr != nil {
			d.Why += ": " + ag.filesErr.Error()
		} else if p.heard() {
			d.Why = "its transcripts hold nothing, and whether the hook events say it ran is not read"
		}
	}
	return d
}

// readStops is the project's stop holds, none when it holds none, and
// when each idle stand-down among them was asked.
func readStops(d paths.Dirs, project string) (map[string]plan.Stop, map[string]time.Time, error) {
	if d.State == "" {
		return nil, nil, errNoDirs
	}
	holds, err := plan.HoldsAt(d.State, project).ReadStopped()
	asleep := map[string]time.Time{}
	for a, h := range holds {
		if h.Reason == plan.Asleep {
			asleep[a] = h.At
		}
		if plan.Wakes(h.Reason) {
			delete(holds, a) // asleep or parked: the next start wakes it
		}
	}
	return holds, asleep, err
}

// holding is the ledger's hold on ag that still stands
// (spec.LedgerHoldingAt), as the last plan logged it; none when the ledger
// could not be read.
func (p *project) holding(ag *agent) (spec.LedgerLine, bool) {
	if p.ledgerErr != nil {
		return spec.LedgerLine{}, false
	}
	if i, ok := spec.LedgerHoldingAt(p.ledger, ag.a.Name); ok {
		return p.ledger[i], true
	}
	return spec.LedgerLine{}, false
}

// heldSince is when the hold on ag began (spec.LedgerHeldSince); none when the
// ledger could not be read.
func (p *project) heldSince(ag *agent) (time.Time, bool) {
	if p.ledgerErr != nil {
		return time.Time{}, false
	}
	return spec.LedgerHeldSince(p.ledger, ag.a.Name)
}

// held says why a held agent is down, and why a queued one waits, in the
// plan's own words. An account's limit reads "queued until 14:40:
// account-1 is at 100% of its 5-hour limit": the agent says what holds it,
// and Needs you does not, since no one can lift a limit before its reset
// (contract.NeedOf).
func (p *project) held(ag *agent, d contract.Derived) contract.Derived {
	if at, ok := p.asleep[ag.a.Name]; ok && d.State == contract.Idle {
		// asked to stand down and still at its prompt: the hook has read
		// nothing yet, in status's words
		d.Why = plan.UnreadWords(p.f, ag.a.Name, at, p.w.now)
		return d
	}
	if h, ok := p.stops[ag.a.Name]; ok && d.State == contract.Held {
		d.Why = fmt.Sprintf("stopped with skein %s; skein start %s --apply or up --apply brings it back", h.By, ag.a.Name)
		return d
	}
	l, ok := p.holding(ag)
	if d.State != contract.Queued || !ok {
		return d
	}
	if why := p.w.r.cfg.Observe.QueuedWhy(l.Reason); why != "" {
		d.Why = why
	}
	return d
}

// heldByLimit is whether an account's limit is what holds ag back.
func (p *project) heldByLimit(ag *agent) bool {
	l, ok := p.holding(ag)
	return ok && strings.HasPrefix(l.Reason, guardcontract.LimitMark)
}

// ended is what the ledger says of ag's last session: both unread when the
// ledger could not be read.
func (p *project) ended(ag *agent) (ran, clean spec.Tri) {
	if p.ledgerErr != nil {
		return spec.Unread, spec.Unread
	}
	return spec.LedgerEnded(p.ledger, ag.a.Name)
}

// noEnd says why the ledger could not say how a session ended.
func (p *project) noEnd() string {
	if p.ledgerErr != nil {
		return "the run ledger, which says whether it stood down cleanly, could not be read: " + p.ledgerErr.Error()
	}
	return "the run ledger holds no start of it, so whether it stood down cleanly is not known"
}

// tree is the agent's process tree now, nil when it has no live process.
func (p *project) tree(ag *agent) []spec.Proc {
	if ag.rec == nil || ag.alive != spec.Yes || p.w.tableErr != nil {
		return nil
	}
	return p.w.table.Tree(ag.rec.Record.PID)
}

// roster is a's name if it names a declared agent, or a session one of them
// runs, and "" otherwise. A session Claude tells apart by a ref, "e2e
// [8f61ba]", is the agent of this project it is named for, whoever else
// declares the name: the project the message was written in is the
// sender's own.
func (p *project) roster(name string) string {
	if _, ok := p.byName[name]; ok {
		return name
	}
	if a := p.bySession[name]; a != "" {
		return a
	}
	if base, ok := refBase(name); ok && p.byName[base] != nil {
		return base
	}
	return ""
}

// inferred is whether name is one of ours only by its ref's base, which
// the page says in its tooltip.
func (p *project) inferred(name string) bool {
	_, own := p.byName[name]
	return !own && p.bySession[name] == "" && p.roster(name) != ""
}

// refBase is the name in "e2e [8f61ba]": a session's name with the short
// ref Claude writes after a name sessions share, hex digits.
func refBase(name string) (string, bool) {
	base, ref, ok := strings.Cut(name, " [")
	ref, closed := strings.CutSuffix(ref, "]")
	if !ok || !closed || len(ref) < 4 {
		return "", false
	}
	for _, c := range ref {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return "", false
		}
	}
	return base, true
}

// fileIDs are the files' keys in the store, as go-files reads each one's
// device and inode, and whether every file there was read: one gone since
// its listing is left out, and one that will not open for any other reason
// makes the list not whole, so nothing is swept on it, since a file not
// read is not a file gone.
func fileIDs(lists ...[]spec.TranscriptEntry) ([]transcriptfact.FileID, bool) {
	var out []transcriptfact.FileID
	for _, l := range lists {
		for _, f := range l {
			id, err := fileID(f)
			switch {
			case err == nil:
				out = append(out, id)
			case !errors.Is(err, fs.ErrNotExist):
				return nil, false
			}
		}
	}
	return out, true
}

// fileID is f's key as the wired transcript reader reads it.
func fileID(f spec.TranscriptEntry) (transcriptfact.FileID, error) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return transcriptfact.FileID{}, err
	}
	return rd.FileID(f.Path)
}

// readLedger is every line of project's ledger under d, as the build wired
// it (spec.WiredLedgerBook).
func readLedger(d paths.Dirs, project string) ([]spec.LedgerLine, int, error) {
	b, err := spec.WiredLedgerBook(d.State)
	if err != nil {
		return nil, 0, err
	}
	return b.LedgerLines(project)
}
