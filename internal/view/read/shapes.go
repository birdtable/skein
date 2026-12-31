package read

// The project shapes: Snapshot, AgentDetail, History and Relations.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNotServed is a project the view does not serve, or one whose roster
// does not read.
var ErrNotServed = errors.New("not served")

// ErrBadRequest is a window, a moment or a bucket that does not read.
var ErrBadRequest = errors.New("bad request")

// feedWindow is how far back the snapshot's feed and its MCP tally reach.
const feedWindow = 24 * time.Hour

// maxFeed is the most events a feed holds, newest first.
const maxFeed = 50

func (w *world) open(name string, since time.Time) (*project, error) {
	if w.projErr != nil {
		return nil, fmt.Errorf("the list of fleets could not be read: %w", w.projErr)
	}
	rp, ok := w.project(name)
	if !ok {
		return nil, Fail(ErrNotServed, "no fleet %s is served here", name)
	}
	f := formationOf(rp)
	if f == nil {
		return nil, Fail(ErrNotServed, "fleet %s is %s (%v)", name, rp.Status, rp.Err)
	}
	return w.gather(f, since, true), nil
}

// Snapshot is /api/v1/p/<project>/snapshot: the project at at, now when at is
// zero.
func (r *Reader) Snapshot(ctx context.Context, name string, at time.Time) (api.Snapshot, error) {
	w := r.world(ctx)
	if at.IsZero() {
		at = w.now
	}
	if at.After(w.now.Add(liveSlack)) {
		return api.Snapshot{}, Fail(ErrBadRequest, "%s is in the future", at.Format(time.RFC3339))
	}
	p, err := w.open(name, at.Add(-feedWindow))
	if err != nil {
		return api.Snapshot{}, err
	}
	return p.snapshot(at.UTC()), nil
}

func (p *project) live(at time.Time) bool { return p.w.now.Sub(at) <= liveSlack }

func (p *project) snapshot(at time.Time) api.Snapshot {
	live := p.live(at)
	s := api.Roster(p.f)
	s.At, s.Live, s.Unread = at, live, append([]api.Unread{}, p.unread...)
	s.Agents = s.Agents[:0]
	for _, ag := range p.agents {
		s.Agents = append(s.Agents, p.apiAgent(ag, at, live))
	}
	if live {
		for _, ag := range p.agents {
			s.Agents = append(s.Agents, p.subagents(ag)...)
		}
	}
	s.Sources = p.sources(live)
	s.Outside = p.outside(at.Add(-feedWindow), at)
	s.NeedsYou = needsYou(p.f.Project, s.Agents, p.heldBy)
	if live {
		s.NeedsYou = p.engineDown(s.NeedsYou, at)
		s.NeedsYou, s.Unread = p.notices(s.NeedsYou, s.Unread)
		s.NeedsYou, s.Unread = p.stalled(s.NeedsYou, s.Unread)
	}
	s.Events = p.events(at.Add(-feedWindow), at, maxFeed)
	s.MCP = top(p.mcp(nil, at.Add(-feedWindow), at), 10)
	if live {
		s.Usage = p.usage()
	}
	var why []api.Unread
	s.Phase, why = p.phase(live)
	s.Unread = append(append(s.Unread, why...), p.common(live)...)
	return s
}

// phase is the project's phase, and why it is unread when it is. A past
// moment's is not kept: the phase file holds only the phase now.
func (p *project) phase(live bool) (*api.Phase, []api.Unread) {
	switch {
	case !live:
		return nil, []api.Unread{unread("the phase", api.FromGit, "the phase file holds only the phase now, not a past moment's")}
	case p.w.r.cfg.Phase == nil:
		return nil, []api.Unread{unread("the phase", api.FromGit, "this view was started without a phase reader")}
	}
	rd, at, err := p.w.r.phase(p.w.ctx, p.f)
	ph, why := phaseOf(rd)
	if err != nil && ph != nil {
		ph.ReadAt = ptr(at.UTC())
		why = append(why, unread("the phase now", api.FromGit, "as of the last read that worked: "+err.Error()))
	}
	return ph, why
}

// phaseOf is a reading in the contract's shape, as the brief and the guards
// take it.
func phaseOf(r spec.PhaseSight) (*api.Phase, []api.Unread) {
	switch {
	case !r.Configured:
		// A project with no [phase] is always building.
		return &api.Phase{Name: "building", Source: api.FromRoster}, nil
	case r.Err != nil:
		return nil, []api.Unread{unread("the phase", api.FromGit, r.Err.Error())}
	}
	out := &api.Phase{Name: r.Name, Since: dateOf(r.Since), Source: api.FromGit}
	if r.Stale {
		return out, []api.Unread{unread("the phase", api.FromGit, "as of the clone's last fetch: the cached read is older than max_age, and this read does not fetch")}
	}
	return out, nil
}

// dateOf is a phase file's since, a time or a date, nil when it is neither.
func dateOf(s string) *time.Time {
	for _, layout := range []string{time.RFC3339, time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return ptr(t.UTC())
		}
	}
	return nil
}

// sources are where this moment came from, in the contract's order.
func (p *project) sources(live bool) []api.Source {
	out := []api.Source{api.FromRoster}
	switch {
	case !live:
	case p.w.r.cfg.Sessions == nil:
		if p.w.recordsErr == nil {
			out = append(out, api.FromRecord)
		}
	default:
		if p.w.listed {
			out = append(out, api.FromList)
		}
		if p.w.anyRecord() {
			out = append(out, api.FromRecord)
		}
	}
	tx, git := false, false
	for _, ag := range p.agents {
		tx = tx || len(ag.files) > 0
		git = git || ag.git != nil
	}
	if tx {
		out = append(out, api.FromTranscript)
	}
	if (live && len(p.hooks) > 0) || (!live && len(p.past.hooks) > 0) {
		out = append(out, api.FromHook)
	}
	if live && p.w.tableErr == nil {
		out = append(out, api.FromProc)
	}
	if live && git {
		out = append(out, api.FromGit)
	}
	if live && p.w.acctsErr == nil {
		out = append(out, api.FromAccounts)
	}
	return out
}

// common is what every project shape could not read, said once.
func (p *project) common(live bool) []api.Unread {
	var out []api.Unread
	if !p.rows {
		out = append(out, unread("the hook events", api.FromHook, "no data: no hook events are read here"))
	}
	switch {
	case live && p.hooksErr != nil:
		out = append(out, unread("the hook events", api.FromHook, p.hooksErr.Error()+": the list and the records say each state"))
	case !live && p.past.read && p.past.err != nil:
		out = append(out, unread("the hook events", api.FromHook, p.past.err.Error()+": each state at that moment is unknown"))
	}
	out = append(out, unread("assignments", api.FromRunLog, "skein assign is not built"))
	if !live {
		return out
	}
	if p.w.tableErr != nil {
		out = append(out, unread("the process table", api.FromProc, p.w.tableErr.Error()))
	}
	for _, u := range p.w.listUnread {
		out = append(out, unread("the session list", api.FromList, u))
	}
	if p.w.acctsErr != nil {
		out = append(out, unread("the accounts", api.FromAccounts, p.w.acctsErr.Error()))
	}
	out = append(out, p.contextsUnread()...)
	if _, err := p.heldNow(); err != nil {
		out = append(out, unread("the starts held on this machine", api.FromRunLog, err.Error()))
	}
	for _, ag := range p.agents {
		if ag.filesErr != nil {
			out = append(out, unread(ag.a.Name+"'s transcripts", api.FromTranscript, ag.filesErr.Error()))
		}
		if ag.gitErr != nil {
			out = append(out, unread(ag.a.Name+"'s worktree", api.FromGit, ag.gitErr.Error()))
		} else if ag.git != nil && ag.git.Why != "" {
			out = append(out, unread(ag.a.Name+"'s unpushed commits", api.FromGit, ag.git.Why))
		}
		if ag.rec != nil && ag.alive == spec.Yes {
			for _, pr := range p.processes(ag) {
				if pr.Bytes == nil {
					out = append(out, unread(fmt.Sprintf("%s's footprint (pid %d)", ag.a.Name, pr.PID), api.FromProc, "the system did not give it"))
				}
			}
		}
	}
	return out
}

// needsYou is what a person can do now about the agents, newest first:
// contract.NeedFor's rule, the one every surface keeps. The runtime's
// waitingFor is the agent's first annotation (apiAgent), and heldBy names
// the guard that holds a queued agent's start.
func needsYou(project string, agents []api.Agent, heldBy func(name string) string) []api.NeedsYou {
	out := []api.NeedsYou{}
	for _, a := range agents {
		need, ok := contract.NeedFor(seenOf(a, heldBy))
		if !ok {
			continue
		}
		what := needWords[need]
		if need == contract.NeedGuard {
			what = a.Why
		}
		out = append(out, api.NeedsYou{Project: project, Agent: a.Name, Kind: string(need), What: what, Since: a.Since})
	}
	sortNeeds(out)
	return out
}

// seenOf is a as contract.NeedFor and contract.Tally read it, but for a
// stalled slot, which no agent's state says.
func seenOf(a api.Agent, heldBy func(name string) string) contract.Seen {
	seen := contract.Seen{State: contract.State(a.State)}
	if len(a.Annotate) > 0 {
		seen.WaitingFor = a.Annotate[0]
	}
	if seen.State == contract.Queued {
		seen.HeldBy = heldBy(a.Name)
	}
	return seen
}

// count is the project's count line, contract.Tally's over its declared
// agents: an agent with two needs counts once, and the notices to the operator,
// which the list holds, are no agent's and not counted.
func (p *project) count(declared []api.Agent) contract.Count {
	seen := make([]contract.Seen, 0, len(declared))
	for _, a := range declared {
		s := seenOf(a, p.heldBy)
		for _, slot := range p.w.stalledSlots().slots {
			s.Stalled = s.Stalled || slot.Holder.Project == p.f.Project && slot.Holder.Agent == a.Name
		}
		seen = append(seen, s)
	}
	return contract.Tally(seen, errors.Is(p.hooksErr, spec.ErrEngineDown))
}

// engineDown adds the fleet's item for an Engine that is down, read from
// the hook events' rows: every tool call is refused until a person starts
// it (contract.NeedEngine).
func (p *project) engineDown(needs []api.NeedsYou, at time.Time) []api.NeedsYou {
	if !errors.Is(p.hooksErr, spec.ErrEngineDown) {
		return needs
	}
	since := at
	needs = append(needs, api.NeedsYou{Project: p.f.Project, Kind: string(contract.NeedEngine), Since: &since,
		What: "the Engine is down, so every tool call is refused: " + reasons.StartEngine()})
	sortNeeds(needs)
	return needs
}

// notices adds to needs the item that says the notices to the operator do
// not get through, decided by spec.FailingOf alone, or to unread why their
// rows were not read: with them unread there is no item (V-9, V-11).
func (p *project) notices(needs []api.NeedsYou, why []api.Unread) ([]api.NeedsYou, []api.Unread) {
	if p.w.r.cfg.Notices == nil {
		return needs, why
	}
	f, err := p.w.r.cfg.Notices(p.w.ctx, p.f.Project)
	switch {
	case err != nil:
		return needs, append(why, unread("notices to you", api.FromRunLog, err.Error()))
	case f == nil:
		return needs, why
	}
	since := f.Since
	needs = append(needs, api.NeedsYou{Project: p.f.Project, Kind: string(contract.NeedNotices), Since: &since,
		Headline: spec.NoticesHeadline, Title: spec.NoticesTitle, What: f.What(time.Local)})
	sortNeeds(needs)
	return needs, why
}

// needWords are each need as the list says it.
var needWords = map[contract.Need]string{ //nolint:gochecknoglobals // a table, read only
	contract.NeedPermission: "waiting on a permission prompt",
	contract.NeedQuestion:   "waiting on an answer",
	contract.NeedLogin:      "waiting on a trust or login step",
	contract.NeedStandDown:  "refused to stand down with unsaved work",
}

// sortNeeds puts the newest first, and those with no time last.
func sortNeeds(n []api.NeedsYou) {
	sort.SliceStable(n, func(i, j int) bool {
		a, b := n[i].Since, n[j].Since
		return a != nil && (b == nil || a.After(*b))
	})
}

// usage is the project's live trees, summed: a sum only when every agent's
// was read.
func (p *project) usage() *api.Usage {
	var mem int64
	var cpu float64
	n, memOK := 0, true
	for _, ag := range p.agents {
		u := usageOf(p.processes(ag))
		if u == nil {
			continue
		}
		n++
		if u.MemMean == nil {
			memOK = false
		} else {
			mem += *u.MemMean
		}
		cpu += *u.CPUMean
	}
	if n == 0 {
		return nil
	}
	u := &api.Usage{CPUMean: ptr(cpu), CPUP95: ptr(cpu), Samples: n, Thin: true, Source: api.FromProc}
	if memOK {
		u.MemMean, u.MemP95, u.MemPeak = ptr(mem), ptr(mem), ptr(mem)
	}
	return u
}

// events are the feed between from and to, newest first: session starts,
// compactions, and messages sideways or to the outside.
func (p *project) events(from, to time.Time, limit int) []api.Event {
	out := []api.Event{}
	in := func(t time.Time) bool { return !t.Before(from) && !t.After(to) }
	for _, ag := range p.agents {
		for _, f := range ag.files {
			for i, s := range f.Starts {
				if in(s) {
					what := "a session started"
					if i > 0 {
						what = "the session took up again after a quiet spell"
					}
					out = append(out, api.Event{At: s, Agent: ag.a.Name, Kind: "start", What: what, Source: api.FromTranscript})
				}
			}
			for _, c := range f.Compactions {
				if in(c) {
					out = append(out, api.Event{At: c, Agent: ag.a.Name, Kind: "compaction", What: "the context was compacted", Source: api.FromTranscript})
				}
			}
		}
	}
	for _, m := range p.msgs {
		if !in(m.at) {
			continue
		}
		switch {
		case m.fromOut || m.toOut:
			out = append(out, api.Event{At: m.at, Agent: first(m.from, m.to, m.fromOut), Kind: "outside", What: m.from + " to " + m.to, Source: api.FromTranscript})
		case p.sideways(m):
			out = append(out, api.Event{At: m.at, Agent: m.from, Kind: "sideways", What: m.from + " to " + m.to, Source: api.FromTranscript})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// first is the end of a message that is the project's own.
func first(from, to string, fromOut bool) string {
	if fromOut {
		return to
	}
	return from
}

// outside is every session the project talked to between from and to that
// is not its own, labelled with its project where another registered one
// declares it.
func (p *project) outside(from, to time.Time) []api.Outside {
	// names are the ends resolved, labels the entries served: a session in
	// no roster is labelled by its own name, so one map would skip it
	names, labels := map[string]bool{}, map[string]bool{}
	out := []api.Outside{}
	for _, m := range p.msgs {
		if m.at.Before(from) || m.at.After(to) {
			continue
		}
		for _, end := range []struct {
			name string
			out  bool
		}{{m.from, m.fromOut}, {m.to, m.toOut}} {
			if !end.out || names[end.name] {
				continue
			}
			names[end.name] = true
			// two refs of one name are one entry
			if o := p.resolveOutside(end.name); !labels[o.Label] {
				labels[o.Label] = true
				out = append(out, o)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

func (p *project) resolveOutside(name string) api.Outside {
	o := api.Outside{Label: name, State: string(contract.Unknown)}
	var hits []string
	// "e2e [8f61ba]" is a session of an agent called e2e that Claude told
	// apart by a ref, which no list says the session of: this project
	// declares no e2e (roster would have it), so the projects that do are
	// whose it may be
	if base, ok := refBase(name); ok {
		name = base
	}
	for _, rp := range p.w.projects {
		f := formationOf(rp)
		if f == nil || f.Project == p.f.Project {
			continue
		}
		if _, ok := f.Agent(name); ok {
			hits = append(hits, f.Project)
		}
	}
	switch len(hits) {
	case 0:
		o.Description = "a session in no roster"
	case 1:
		o.Label, o.Project, o.Agent = hits[0]+" · "+name, hits[0], name
		o.Description = "an agent of " + hits[0]
	default:
		parts := make([]string, len(hits))
		for i, h := range hits {
			parts[i] = h + "'s"
		}
		o.Label = name + ": " + strings.Join(parts[:len(parts)-1], ", ") + " or " + parts[len(parts)-1] + "?"
		return o
	}
	// what the session list already says of a live session by that name:
	// its state and its working folder; unread stays unknown and nil
	if title := p.w.terminalTitle(name); title != "" {
		o.Description += " (Superset terminal " + strconv.Quote(title) + ")"
	}
	for _, s := range p.w.r.cfg.Observe.Others(p.w.records, p.w.alive) {
		if s.Err == nil && s.Name == name && s.Runs == spec.Yes {
			o.State = string(s.State)
			if s.Cwd != "" {
				o.Dir = new(p.w.r.tilde(s.Cwd))
			}
		}
	}
	return o
}

// tilde writes a folder under the person's home as ~/..., as the page shows
// the folders it names, with / between its parts on every system.
func (r *Reader) tilde(dir string) string {
	home := filepath.Dir(r.cfg.ClaudeHome)
	if home == "" || home == "." || home == string(filepath.Separator) {
		return dir
	}
	if dir == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(dir, home+string(filepath.Separator)); ok {
		return "~/" + filepath.ToSlash(rest)
	}
	return dir
}

// mcp is the MCP use between from and to: one agent's, or every agent's
// with ag nil, by server, busiest first.
func (p *project) mcp(only *agent, from, to time.Time) []api.MCPServer {
	servers := map[string]*api.MCPServer{}
	for k, t := range p.mcpTools(only, from, to) {
		s := servers[k.server]
		if s == nil {
			s = &api.MCPServer{Server: k.server, Tools: []api.MCPTool{}}
			if strings.HasPrefix(k.server, "plugin_") {
				s.Source = "plugin"
			}
			servers[k.server] = s
		}
		s.Tools = append(s.Tools, *t)
		s.Calls += t.Calls
		s.Errors += t.Errors
		if t.Last.After(s.Last) {
			s.Last = t.Last
		}
	}
	out := make([]api.MCPServer, 0, len(servers))
	for _, s := range servers {
		sort.Slice(s.Tools, func(i, j int) bool {
			if s.Tools[i].Calls != s.Tools[j].Calls {
				return s.Tools[i].Calls > s.Tools[j].Calls
			}
			return s.Tools[i].Tool < s.Tools[j].Tool
		})
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Calls != out[j].Calls {
			return out[i].Calls > out[j].Calls
		}
		return out[i].Server < out[j].Server
	})
	return out
}

type mcpKey struct{ server, tool string }

// mcpTools are the calls of each server's tool in the hours that meet the
// window.
func (p *project) mcpTools(only *agent, from, to time.Time) map[mcpKey]*api.MCPTool {
	tools := map[mcpKey]*api.MCPTool{}
	for _, ag := range p.agents {
		if only != nil && ag != only {
			continue
		}
		for _, f := range ag.files {
			for _, c := range f.MCP {
				if c.Hour.Add(time.Hour).Before(from) || c.Hour.After(to) {
					continue
				}
				k := mcpKey{c.Server, c.Tool}
				t := tools[k]
				if t == nil {
					t = &api.MCPTool{Tool: c.Tool}
					tools[k] = t
				}
				t.Calls += c.Calls
				t.Errors += c.Errors
				if c.Last.After(t.Last) {
					t.Last = c.Last
				}
			}
		}
	}
	return tools
}

func top(s []api.MCPServer, n int) []api.MCPServer {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Window is a from and a to, with defaults: to is now, from a day before.
type Window struct{ From, To time.Time }

// window is win with its defaults, capped at cleanupPeriodDays of the homes
// in dirs (none: ClaudeDir's).
func (w *world) window(win Window, dirs ...string) (Window, error) {
	if win.To.IsZero() {
		win.To = w.now
	}
	if win.From.IsZero() {
		win.From = win.To.Add(-feedWindow)
	}
	if !win.From.Before(win.To) {
		return win, Fail(ErrBadRequest, "from %s is not before to %s", win.From.Format(time.RFC3339), win.To.Format(time.RFC3339))
	}
	// No window reaches past what a transcript can
	// still hold, so no answer reads every transcript a month left
	if days := max(w.r.cleanup(dirs...), api.MinWindowDays); win.To.Sub(win.From) > time.Duration(days)*24*time.Hour {
		return win, Fail(ErrWindowCap, "a window of %s, and one answer covers at most %d days (cleanupPeriodDays, or 30)",
			win.To.Sub(win.From).Round(time.Minute), days)
	}
	win.From, win.To = win.From.UTC(), win.To.UTC()
	return win, nil
}

// maxSteps is the most steps an agent's detail lists, newest first.
const maxSteps = 200

// Agent is /api/v1/p/<project>/agents/<agent> over a window.
func (r *Reader) Agent(ctx context.Context, name, agentName string, win Window) (api.AgentDetail, error) {
	w := r.world(ctx)
	win, err := w.window(win, r.agentHome(ctx, name, agentName)...)
	if err != nil {
		return api.AgentDetail{}, err
	}
	p, err := w.open(name, earlier(win.From, win.To.Truncate(24*time.Hour)))
	if err != nil {
		return api.AgentDetail{}, err
	}
	ag := p.byName[agentName]
	if ag == nil {
		return api.AgentDetail{}, Fail(ErrNotServed, "%s declares no agent %s", name, agentName)
	}
	live := p.live(win.To)
	d := api.AgentDetail{Schema: api.Schema, Project: name, From: win.From, To: win.To, Agent: p.apiAgent(ag, win.To, live),
		Steps: []api.Step{}, Lifecycle: []api.Event{}, Messages: []api.Message{}, Background: []api.Background{}, Process: []api.Process{},
		Unread: []api.Unread{unread("where it left off", api.FromGit, "the team run log's NOW line is not read (001)")}}
	in := func(t time.Time) bool { return !t.Before(win.From) && !t.After(win.To) }
	for _, f := range ag.files {
		p.fileDetail(&d, ag, f, in)
	}
	sort.SliceStable(d.Steps, func(i, j int) bool { return d.Steps[i].At.After(d.Steps[j].At) })
	if len(d.Steps) > maxSteps {
		d.Steps = d.Steps[:maxSteps]
	}
	sort.SliceStable(d.Lifecycle, func(i, j int) bool { return d.Lifecycle[i].At.After(d.Lifecycle[j].At) })
	sort.SliceStable(d.Background, func(i, j int) bool { return d.Background[i].Start.After(d.Background[j].Start) })
	d.Tokens = p.tokens(ag, win)
	for _, m := range p.msgs {
		if in(m.at) && (m.from == agentName && !m.fromOut || m.to == agentName && !m.toOut) {
			d.Messages = append(d.Messages, p.apiMessage(m))
		}
	}
	d.MCP = p.mcp(ag, win.From, win.To)
	if live {
		if ps := p.processes(ag); ps != nil {
			d.Process = ps
		}
	}
	d.Unread = append(d.Unread, p.common(live)...)
	return d, nil
}

// fileDetail adds one transcript's steps, lifecycle and background work in
// the window to d.
func (p *project) fileDetail(d *api.AgentDetail, ag *agent, f *spec.TranscriptFile, in func(time.Time) bool) {
	for _, s := range f.Steps {
		if in(s.At) {
			d.Steps = append(d.Steps, api.Step{At: s.At, Tool: s.Tool, Target: redact(s.Target), OK: s.OK, Millis: s.Millis})
		}
	}
	for i, s := range f.Starts {
		if in(s) {
			what := "a session started"
			if i > 0 {
				what = "the session took up again after a quiet spell"
			}
			d.Lifecycle = append(d.Lifecycle, api.Event{At: s, Agent: ag.a.Name, Kind: "start", What: what, Source: api.FromTranscript})
		}
	}
	for _, c := range f.Compactions {
		if in(c) {
			d.Lifecycle = append(d.Lifecycle, api.Event{At: c, Agent: ag.a.Name, Kind: "compaction", What: "the context was compacted", Source: api.FromTranscript})
		}
	}
	if f != ag.current && in(f.Last) {
		d.Lifecycle = append(d.Lifecycle, api.Event{At: f.Last, Agent: ag.a.Name, Kind: "last", What: "the session's last line", Source: api.FromTranscript})
	}
	var live map[int]bool
	if f == ag.current {
		live = p.shellsLive(ag, time.Time{})
	}
	for i, b := range f.Background {
		if !in(b.Start) {
			continue
		}
		st := b.Status
		gone := f != ag.current || ag.alive != spec.Yes || ag.before(b.Start)
		switch {
		case gone:
		case b.Kind == spec.BackgroundShell || b.Kind == spec.BackgroundMonitor:
			gone = !live[i] // no live shell of its tree stands behind it
		case b.Kind == spec.BackgroundSubagent && !b.Async:
			gone = d.Agent.State != string(contract.Working)
		case b.Kind == spec.BackgroundSubagent:
			gone = d.Agent.State != string(contract.Working) || !p.growing(ag, b.ID)
		}
		if b.End == nil && gone {
			st = string(contract.Unknown) // its session, or the process it ran under, ended with it listed
		}
		w := api.Background{Kind: b.Kind, What: redact(b.What), Status: st, Start: b.Start, End: b.End, Tokens: b.Tokens}
		if b.Kind == spec.BackgroundSubagent {
			w.Type, _, _ = strings.Cut(b.What, ":")
		}
		d.Background = append(d.Background, w)
	}
}

func (p *project) apiMessage(m message) api.Message {
	var text *string
	if t, ok := m.text(); ok {
		text = ptr(redact(t))
	}
	return api.Message{At: m.at, From: m.from, To: m.to, Text: text, Provenance: m.provenance,
		Delivered: m.delivered, Sideways: p.sideways(m), Outside: m.fromOut || m.toOut, Inferred: m.inferred}
}

// tokens are the agent's spend over the window and since midnight (UTC),
// its subagents' included, in buckets of an hour, or a minute for a window
// of two hours or less.
func (p *project) tokens(ag *agent, win Window) api.Tokens {
	t := api.Tokens{Buckets: []api.TokenBucket{}, Source: api.FromTranscript}
	if ag.filesErr != nil && len(ag.files) == 0 {
		return t
	}
	size := time.Hour
	if win.To.Sub(win.From) <= 2*time.Hour {
		size = time.Minute
	}
	day := win.To.Truncate(24 * time.Hour)
	var window, today api.TokenCount
	buckets := map[int64]*api.TokenCount{}
	add := func(files []*spec.TranscriptFile) {
		for _, f := range files {
			if f.Last.Before(day) && f.Last.Before(win.From) {
				continue
			}
			for m, v := range f.Minutes {
				at := time.Unix(m*60, 0).UTC()
				if !at.Before(day) && !at.After(win.To) {
					addTokens(&today, v.Tokens)
				}
				if at.Before(win.From) || at.After(win.To) {
					continue
				}
				addTokens(&window, v.Tokens)
				k := at.Truncate(size).Unix()
				if buckets[k] == nil {
					buckets[k] = &api.TokenCount{}
				}
				addTokens(buckets[k], v.Tokens)
			}
		}
	}
	add(ag.files)
	add(ag.subs)
	t.Window, t.Today = &window, &today
	keys := make([]int64, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		t.Buckets = append(t.Buckets, api.TokenBucket{Start: time.Unix(k, 0).UTC(), Tokens: *buckets[k]})
	}
	return t
}

// Relations is /api/v1/p/<project>/relations: an agent's chain to the
// operator, who reports to it, what it spawned and whom it messaged, over a
// window.
func (r *Reader) Relations(ctx context.Context, name, agentName string, win Window) (api.Relations, error) {
	w := r.world(ctx)
	win, err := w.window(win, r.agentHome(ctx, name, agentName)...)
	if err != nil {
		return api.Relations{}, err
	}
	p, err := w.open(name, win.From)
	if err != nil {
		return api.Relations{}, err
	}
	ag := p.byName[agentName]
	if ag == nil {
		return api.Relations{}, Fail(ErrNotServed, "%s declares no agent %s", name, agentName)
	}
	rel := api.Relations{Schema: api.Schema, Agent: agentName, From: win.From, To: win.To,
		Chain: []string{}, Reports: []string{}, Spawned: []string{}, Messaged: []string{}}
	for up := ag.a.Parent(); ; {
		rel.Chain = append(rel.Chain, up)
		next, ok := p.f.Agent(up)
		if up == formation.Operator || !ok {
			break
		}
		up = next.Parent()
	}
	for _, k := range p.f.Children(agentName) {
		rel.Reports = append(rel.Reports, k.Name)
	}
	spawned := map[string]bool{}
	for _, f := range ag.files {
		for _, b := range f.Background {
			if b.Kind == spec.BackgroundSubagent && !b.Start.Before(win.From) && !b.Start.After(win.To) {
				spawned[agentName+"/"+strings.SplitN(b.What, ":", 2)[0]] = true
			}
		}
	}
	messaged := map[string]bool{}
	for _, m := range p.msgs {
		if m.at.Before(win.From) || m.at.After(win.To) {
			continue
		}
		switch {
		case m.from == agentName && !m.fromOut:
			messaged[m.to] = true
		case m.to == agentName && !m.toOut:
			messaged[m.from] = true
		}
	}
	rel.Spawned, rel.Messaged = sorted(spawned), sorted(messaged)
	return rel, nil
}

func sorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// served are the projects a reader serves, for the server's routes.
func (r *Reader) served() ([]spec.OpenedProject[*formation.Formation], error) {
	if r.cfg.Projects == nil {
		return nil, nil
	}
	return r.cfg.Projects()
}

func addTokens(dst *api.TokenCount, t spec.TranscriptTokens) {
	dst.Input += t.Input
	dst.Output += t.Output
	dst.CacheRead += t.CacheRead
	dst.CacheWrite += t.CacheWrite
}

// Fail is an error of kind, which the server answers with its status, and
// whose words are the message alone.
func Fail(kind error, format string, a ...any) error {
	return coded{kind: kind, msg: fmt.Sprintf(format, a...)}
}

type coded struct {
	kind error
	msg  string
}

func (c coded) Error() string { return c.msg }
func (c coded) Unwrap() error { return c.kind }
