package read

// One agent, as the contract's Agent: the roster's part, then what the
// record, the process table, the transcripts, git and the switcher said.

import (
	"cmp"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// heartbeatWindow is the contract's: turns a minute over the last 30.
const heartbeatWindow = 30 * time.Minute

// liveSlack is how far before now a moment still counts as now.
const liveSlack = time.Minute

func ptr[T any](v T) *T { return &v }

// apiAgent is ag at at: now's state from every source, a past moment's
// from the hook events alone, with the transcripts' part.
func (p *project) apiAgent(ag *agent, at time.Time, live bool) api.Agent {
	a := ag.a
	out := api.Agent{Name: a.Name, Role: a.Role, Team: a.Team, ReportsTo: a.Parent(), Kind: "declared",
		Model: a.Model, Effort: a.Effort}
	// The agent's line names only what it sets itself: its kind file, the
	// roster's defaults and machine.toml set the rest, as status and
	// the start read them.
	e, resolved := p.effective(a.Name)
	if resolved {
		out.Model, out.Effort = cmp.Or(out.Model, e.Model), cmp.Or(out.Effort, e.Effort)
	}
	if p.onDemand(a) {
		out.Desired = "on demand"
	}
	// the roster's summary, or its kind's
	if s := cmp.Or(a.Summary, e.Summary); s != "" {
		out.Responsibility = ptr(s)
	}
	if out.Model == "" && ag.current != nil && ag.current.Model != "" {
		out.Model = ag.current.Model
	}
	if live {
		d := p.derive(ag)
		out.State, out.Why = string(d.State), d.Why
		if d.Source != "" {
			out.StateSource = ptr(api.Source(d.Source))
		}
		if d.Note != "" {
			out.Annotate = append(out.Annotate, d.Note)
		}
		if ag.rec != nil && ag.alive == spec.Yes {
			if t := ag.rec.Record.Since(); !t.IsZero() {
				out.Since = ptr(t.UTC())
			}
		}
		// a queued agent has waited since its hold began, not since the window
		if h, ok := p.holdOn(ag.a.Name); ok && d.State == contract.Queued {
			out.HeldByLimit = h.byLimit()
			if !h.since.IsZero() {
				out.Since = new(h.since.UTC())
			}
		}
	} else {
		d := p.pastState(ag, at)
		out.State, out.Why = string(d.State), d.Why
		if d.Source != "" {
			out.StateSource = ptr(api.Source(d.Source))
		}
		if d.Note != "" {
			out.Annotate = append(out.Annotate, d.Note)
		}
	}
	out.Context = p.context(ag, at, live)
	out.Turns = p.beats(ag, at)
	if out.Turns != nil {
		n := 0
		for _, v := range out.Turns {
			n += v
		}
		out.Heartbeat = ptr(float64(n) / heartbeatWindow.Minutes())
	}
	if live {
		p.liveParts(ag, &out)
	}
	return out
}

// liveParts are what only now has: what ag does, its account, its
// process, its worktree and its config against the roster.
func (p *project) liveParts(ag *agent, out *api.Agent) {
	a := ag.a
	out.Doing = doing(ag, out.State)
	if out.Doing == nil {
		out.Last = last(ag)
	}
	out.Account = p.account(ag)
	if ag.rec != nil && ag.rec.Home != "" {
		out.Home = ptr(ag.rec.Home)
	}
	if e, ok := p.effective(a.Name); ag.binding != nil && (!ok || e.RemoteControl) {
		// skein passes --remote-control=<project> · <agent>: only a
		// session skein started, which its binding shows, has that name.
		out.Open.RemoteControl = ptr(spec.RemoteName(p.f.Project, a.Name))
	}
	out.Usage = usageOf(p.processes(ag))
	// the worktree git was read in, which the page names
	if ag.git != nil {
		out.Git = &api.Worktree{Path: ag.dir, Branch: ag.git.Branch, Dirty: ag.git.Dirty, Unpushed: ag.git.Unpushed, Source: api.FromGit}
	}
	// the tokens since midnight, as the detail's: the page's Tokens tab and
	// the fleet's totals read them here, and the field was never filled
	if t := p.tokens(ag, Window{From: p.w.now.Truncate(24 * time.Hour), To: p.w.now}); t.Today != nil {
		out.Today = t.Today
	}
	if ag.binding != nil && contract.State(out.State).Running() {
		out.Config = p.drift(ag)
	}
	out.Background, out.Work = p.work(ag, out.State)
}

// work is what the live session ran beside itself since midnight, from its
// transcript: each shell, monitor, workflow and subagent, and the
// count of those still running, behind the agent's panel, the Background
// tab and the fleet's counts. Null with no session read: unread, never 0.
// A shell or monitor runs only while a live shell of the agent's
// process tree stands behind it, a foreground subagent only while the
// agent works, and a background one only while the agent works and the
// subagent's own transcript still grows.
func (p *project) work(ag *agent, now string) (*api.BackgroundCount, []api.Background) {
	if ag.current == nil {
		return nil, []api.Background{}
	}
	from := p.w.now.Truncate(24 * time.Hour)
	n := &api.BackgroundCount{Source: api.FromTranscript}
	out := []api.Background{}
	live := p.shellsLive(ag, from)
	for i, b := range ag.current.Background {
		if b.Start.Before(from) {
			continue
		}
		st := b.Status
		open := b.End == nil && ag.alive == spec.Yes && !ag.before(b.Start)
		switch {
		case !open:
		case b.Kind == spec.BackgroundShell || b.Kind == spec.BackgroundMonitor:
			open = live[i]
		case b.Kind == spec.BackgroundSubagent && !b.Async:
			open = now == string(contract.Working)
		case b.Kind == spec.BackgroundSubagent:
			open = now == string(contract.Working) && p.growing(ag, b.ID)
		}
		if b.End == nil && !open {
			st = string(contract.Unknown) // its session, or the process it ran under, ended with it listed
		}
		w := api.Background{Kind: b.Kind, What: redact(b.What), Status: st, Start: b.Start, End: b.End, Tokens: b.Tokens}
		if b.Kind == spec.BackgroundSubagent {
			w.Type, _, _ = strings.Cut(b.What, ":")
		}
		out = append(out, w)
		if !open {
			continue
		}
		switch b.Kind {
		case spec.BackgroundShell:
			n.Shells++
		case spec.BackgroundMonitor:
			n.Monitors++
		case spec.BackgroundWorkflow:
			n.Workflows++
		case spec.BackgroundSubagent:
			n.Subagents++
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return n, out
}

// growing is whether the subagent the launch named wrote a line of its own
// transcript in the last two minutes. None found, or no id, is not.
func (p *project) growing(ag *agent, id string) bool {
	if id == "" {
		return false
	}
	for _, f := range ag.subs {
		if filepath.Base(f.Path) == "agent-"+id+".jsonl" {
			return p.w.now.Sub(f.Last) <= subGrowth
		}
	}
	return false
}

// subGrowth is how recent a subagent's last line is while it runs.
const subGrowth = 2 * time.Minute

// shellsLive is which of the agent's shells and monitors since from a live
// process stands behind, by their index in its transcript's list. The
// table names a program and never its arguments, so the match is the start:
// a shell of the agent's tree that started within a few seconds of the
// launch. A shell whose start is not a time (Linux's clock ticks) goes, as
// a count, to the latest launches no start matched. No tree read, none.
func (p *project) shellsLive(ag *agent, from time.Time) map[int]bool {
	tree := p.tree(ag)
	if len(tree) == 0 {
		return nil
	}
	var timed []time.Time
	untimed := 0
	for _, pr := range tree[1:] {
		if kindOf(pr, false, tree[0].PID) != "shell" {
			continue
		}
		if t, ok := p.procStart(pr.Start); ok {
			timed = append(timed, t)
		} else {
			untimed++
		}
	}
	live := map[int]bool{}
	var rest []int
	bg := ag.current.Background
	for i, b := range bg {
		if b.End != nil || b.Start.Before(from) || (b.Kind != spec.BackgroundShell && b.Kind != spec.BackgroundMonitor) {
			continue
		}
		k := slices.IndexFunc(timed, func(t time.Time) bool {
			d := t.Sub(b.Start)
			return d > -2*time.Second && d < 10*time.Second
		})
		if k < 0 {
			rest = append(rest, i)
			continue
		}
		live[i] = true
		timed = slices.Delete(timed, k, k+1)
	}
	slices.SortFunc(rest, func(a, b int) int { return bg[a].Start.Compare(bg[b].Start) })
	for j := len(rest) - 1; j >= 0 && untimed > 0; j-- {
		live[rest[j]] = true
		untimed--
	}
	return live
}

// before is whether t is earlier than the start of the process the agent's
// session runs in now: a shell, monitor or subagent launched then was the
// process before a resume's, which took it with it, whatever its transcript
// left open. False where the start can't be read.
func (ag *agent) before(t time.Time) bool {
	if ag.rec == nil || ag.rec.Record.StartedAt <= 0 {
		return false
	}
	return t.Before(time.UnixMilli(ag.rec.Record.StartedAt))
}

// config is the project's whole config, read once per project read.
func (p *project) config() (*roster.Tree, error) {
	p.cfgOnce.Do(func() {
		p.cfg, p.cfgErr = rostertree.Load(rostertree.Paths{Roster: p.f.Path(), Machine: p.machineFile(), Dirs: p.dirs()})
	})
	return p.cfg, p.cfgErr
}

// dirs is the reader's folders, none where p has no reader.
func (p *project) dirs() paths.Dirs {
	if p.w != nil && p.w.r != nil {
		return p.w.r.dirs()
	}
	return paths.Dirs{}
}

// machineFile is the machine.toml the reader was given, the same one Home
// reads: "" where it names none, which is no machine level.
func (p *project) machineFile() string {
	if p.w != nil && p.w.r != nil {
		return p.w.r.cfg.MachineFile
	}
	return ""
}

// procStart is when a process started, from the table's start text, as the
// reader was handed it: false where it was handed no reader of the text.
func (p *project) procStart(start string) (time.Time, bool) {
	if p.w == nil || p.w.r == nil || p.w.r.cfg.ProcStart == nil {
		return time.Time{}, false
	}
	return p.w.r.cfg.ProcStart(start)
}

// effective is name's config with every level applied: false when it
// could not be read, and the agent's own line is all there is.
func (p *project) effective(name string) (roster.Effective, bool) {
	t, err := p.config()
	if err != nil {
		return roster.Effective{}, false
	}
	e, err := t.Resolve(name)
	return e, err == nil
}

// onDemand reads start as plan, up and status do: from the config tree,
// where a kind's file or the agent's own sets it too, else the
// roster's line the view was handed.
func (p *project) onDemand(a roster.Agent) bool {
	if t, err := p.config(); err == nil {
		if r, ok := t.Formation.Agent(a.Name); ok {
			return r.OnDemand()
		}
	}
	return a.OnDemand()
}

// limit is the context name compacts at: its own line's, or the level
// that sets it, as the start passes --autocompact. 0 is unread.
func (p *project) limit(a roster.Agent) int {
	if a.Context > 0 {
		return a.Context
	}
	if e, ok := p.effective(a.Name); ok {
		return e.Context
	}
	return 0
}

// drift is ag's config at its start against the roster now.
func (p *project) drift(ag *agent) *api.ConfigDrift {
	if _, err := p.config(); err != nil {
		return &api.ConfigDrift{Started: ag.binding.Config, Fields: []string{}, Unread: p.cfgErr.Error()}
	}
	d := startconfig.DriftOf(p.w.ctx, p.cfg, ag.a.Name, ag.binding.Config)
	return &api.ConfigDrift{Started: d.Started, Now: d.Now, Changed: d.Changed(), Fields: d.Fields(), Unread: d.Unread}
}

// context is ag's context, now's as its row says it and a past moment's as
// its transcripts have it at the last reply by then, with the compactions
// its transcripts hold so far.
func (p *project) context(ag *agent, at time.Time, live bool) *api.Context {
	var comp *int
	used, best := contextAt(ag.files, at)
	if best != nil {
		n := 0
		for _, c := range best.Compactions {
			if !c.After(at) {
				n++
			}
		}
		comp = &n
	}
	limit := p.limit(ag.a)
	if live {
		used = nil
		if c := p.shownContext(ag.a.Name); c != nil {
			used, limit = c.Used, c.Limit
		}
	}
	if used == nil && limit == 0 {
		return nil
	}
	src := api.FromTranscript
	if used == nil {
		src = api.FromRoster
	}
	return &api.Context{Used: used, Limit: limit, Compactions: comp, Source: src}
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// beats is ag's heartbeat line: its transcripts' replies and tool calls in
// each minute of the 30 up to at, oldest first, from their own
// timestamps. Nil when no transcript of it could be read, so the page
// draws the dash, never a line of zeros.
func (p *project) beats(ag *agent, at time.Time) []int {
	if ag.filesErr != nil && len(ag.files) == 0 {
		return nil
	}
	n := int(heartbeatWindow.Minutes())
	to := at.Unix() / 60
	out := make([]int, n)
	for _, f := range ag.files {
		if f.Last.Before(at.Add(-heartbeatWindow)) || f.First.After(at) {
			continue
		}
		for m, v := range f.Minutes {
			if i := n - 1 - int(to-m); i >= 0 && i < n {
				out[i] += v.Replies + v.Tools
			}
		}
	}
	return out
}

// doing is the tool in flight in a working session, from its transcript:
// a call with no result yet. Its summary is nobody's to write.
func doing(ag *agent, st string) *api.Doing {
	if st != string(contract.Working) || ag.current == nil || ag.current.Open == nil {
		return nil
	}
	o := ag.current.Open
	return &api.Doing{Tool: o.Tool, Target: redact(o.Target), Since: o.At, Source: api.FromTranscript}
}

// last is the session's newest call when none is in flight, for "last:
// Bash 4 min ago": its start, never a duration.
func last(ag *agent) *api.Doing {
	if ag.current == nil || len(ag.current.Steps) == 0 {
		return nil
	}
	o := ag.current.Steps[len(ag.current.Steps)-1]
	return &api.Doing{Tool: o.Tool, Target: redact(o.Target), Since: o.At, Source: api.FromTranscript}
}

// account is the account the agent's live session runs on, nil when it
// is not live or the switcher does not say.
//
// A session read in a labelled home runs on the account that home runs on
// now, so a cswap swap since its start is seen; one read from ClaudeDir
// alone, by the folder its record is in. The name is the account's label,
// never its email.
func (p *project) account(ag *agent) *string {
	if ag.rec == nil || ag.alive != spec.Yes || p.w.acctsErr != nil {
		return nil
	}
	if ag.binding != nil && ag.binding.Account != "" {
		// the account the session started on, which its binding names
		return ptr(ag.binding.Account)
	}
	if label := ag.rec.Home; label != "" {
		for _, h := range p.w.r.cfg.homes() {
			if h.Label == label {
				if name, ok := p.w.accts.OfHome(h); ok {
					return new(name)
				}
			}
		}
		return nil
	}
	if name, ok := p.w.accts.OfFolder(p.w.sessions, p.w.r.cfg.ClaudeHome); ok {
		return new(name)
	}
	return nil
}

// processes is the agent's tree now, each with its footprint.
func (p *project) processes(ag *agent) []api.Process {
	tree := p.tree(ag)
	if tree == nil {
		return nil
	}
	out := make([]api.Process, 0, len(tree))
	for i, pr := range tree {
		out = append(out, api.Process{PID: pr.PID, Name: pr.Name, Kind: kindOf(pr, i == 0, tree[0].PID),
			Bytes: p.w.footprint(pr.PID), RSS: ptr(pr.RSS), CPU: ptr(pr.CPU)})
	}
	return out
}

// kindOf says what a process of an agent's tree is, from its name and
// place, never its arguments: the runtime at the root, a stdio MCP server
// started by it, a shell, or other.
func kindOf(pr spec.Proc, root bool, rootPID int) string {
	name := strings.ToLower(path.Base(pr.Name))
	switch {
	case root:
		return "runtime"
	case strings.Contains(name, "mcp"):
		return "mcp"
	case name == "bash" || name == "zsh" || name == "sh" || name == "fish" || name == "dash":
		return "shell"
	case pr.PPID == rootPID && (name == "node" || name == "npx" || name == "uvx" || name == "uv" ||
		strings.HasPrefix(name, "python") || name == "bun" || name == "deno" || name == "docker"):
		return "mcp"
	}
	return "other"
}

// usageOf is one sample of a tree: the footprint summed, which is only a
// sum when every process's was read, and the CPU summed. One sample is
// thin, and says so.
func usageOf(ps []api.Process) *api.Usage {
	if ps == nil {
		return nil
	}
	var mem int64
	var cpu float64
	memOK := true
	for _, pr := range ps {
		if pr.Bytes == nil {
			memOK = false
		} else {
			mem += *pr.Bytes
		}
		if pr.CPU != nil {
			cpu += *pr.CPU
		}
	}
	u := &api.Usage{CPUMean: ptr(cpu), CPUP95: ptr(cpu), Samples: 1, Thin: true, Source: api.FromProc}
	if memOK {
		u.MemMean, u.MemP95, u.MemPeak = ptr(mem), ptr(mem), ptr(mem)
	}
	return u
}

// subagents are the subagents the agent's live session is waiting on now:
// a foreground Agent call with no result yet.
func (p *project) subagents(ag *agent) []api.Agent {
	if ag.current == nil || ag.alive != spec.Yes {
		return nil
	}
	var out []api.Agent
	for _, b := range ag.current.Background {
		if b.Kind != spec.BackgroundSubagent || b.End != nil || b.Async || ag.before(b.Start) {
			continue
		}
		name := ag.a.Name + "/" + strings.SplitN(b.What, ":", 2)[0]
		out = append(out, api.Agent{Name: name, Role: "subagent", ReportsTo: ag.a.Name, Kind: "subagent", Parent: ag.a.Name,
			State: string(contract.Working), Since: new(b.Start)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
