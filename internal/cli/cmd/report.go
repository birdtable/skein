package cmd

// report, the morning report, and
// the watch round the reconcile runs on its timer. Both
// only read the fleet; the round's one act is to tell people.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/runlogs"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/app/statusread"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	morning "github.com/birdtable/skein/internal/report"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/view/read"
	"github.com/birdtable/skein/internal/watch"
)

// reportNow is the report's clock.
var reportNow = time.Now

// MorningReport prints the morning report.
func MorningReport(d paths.Dirs, o ReportOptions) int {
	now := reportNow()
	since, err := ParseSince(o.Since, now)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%v", err))
	}
	f, code := load(d, o.File)
	if f == nil {
		return code
	}
	if code := wakeForPart(context.Background(), d, "to read the report", o.JSON); code != 0 { //nolint:forbidigo // the command has no context of its own, as ReadStatus below
		return code
	}
	var lookUnread string
	if o.Since == "" && !o.Check { // a verdict keeps the whole night, whenever the person last looked
		since, lookUnread = sinceLooked(context.Background(), d, f.Project, since, now) //nolint:forbidigo // the command has no context of its own, as ReadStatus below
	}
	st, code := ReadStatus(context.Background(), d, f.Path())             //nolint:forbidigo // the command has no context of its own, as on main (the line only takes the run's Dirs)
	g := reportGather(context.Background(), f, st, code == 0, since, now) //nolint:forbidigo // the command has no context of its own, as ReadStatus above
	in := morning.Inputs{Project: f.Project, Since: since, Now: now, Agents: g.agents, Events: g.events, EventsErr: g.eventsErr,
		Logs: g.logs, LogsErr: g.logsErr, Findings: g.findings, Fields: fieldsOf(rootCtx(), d, f.Project), Disk: append(diskLines(d, f.Project, false), reportSizes(d, now)), Budgets: st.Budgets, Flags: f.ReportFlags, Questions: morning.ReadQuestions(context.Background(), EngineLedger, EngineNotices, d.State, f.Project, since)} //nolint:forbidigo // the command has no context of its own, as gatherFleet's above
	heldBy(d, f.Project, st, in.Agents)
	in.EngineDown = engineIsDown(context.Background(), d)                                                                                              //nolint:forbidigo // the command has no context of its own, as ReadStatus above
	in.Spans, in.SpansErr = reportSpans(context.Background(), d, spec.ReportAsk{Project: f.Project, From: since, To: now, WakeWithin: f.WakeWithin()}) //nolint:forbidigo // the command has no context of its own, as ReadStatus above
	readJudged(&in, statusread.Reader{Dirs: d, Project: f.Project}.Judged(f.AgentNames(), since, now), f.NoteHeldAfter())
	r := morning.Build(in.WithNight(context.Background(), EngineSizes, d.State, statusread.RuntimeVersion)) //nolint:forbidigo // the command has no context of its own, as ReadStatus above
	r.Unread = append(g.unread, r.Unread...)
	if lookUnread != "" {
		r.Unread = append(r.Unread, lookUnread)
	}
	if o.Check {
		return printVerdict(r.Check(f.NightMin()), o.JSON)
	}
	if o.JSON {
		return printJSON(r)
	}
	fmt.Print(morning.Markdown(r))
	return 0
}

// sinceLooked is where a report with no --since starts: the app's last look
// at project, and night where nobody has looked. A look that can't be read
// keeps night and is said (R5). The report never moves it.
func sinceLooked(ctx context.Context, d paths.Dirs, project string, night, now time.Time) (time.Time, string) {
	at, err := engineKept(d.State).AppLooked(ctx, project)
	switch {
	case errors.Is(err, spec.ErrEngineNeverRan):
	case err != nil:
		return night, "when you last looked in the app, so this starts at 18:00: " + err.Error()
	case at.After(now):
		return night, "when you last looked in the app is read as " + at.In(now.Location()).Format(time.DateTime) + ", which is still to come, so this starts at 18:00"
	case !at.IsZero():
		return at.In(now.Location()), ""
	}
	return night, ""
}

// heldBy adds to each queued agent of agents the guard that holds its start,
// read from the hold the ledger says stands, and its why from st. An unread
// ledger leaves both out: the report's own ledger line says so.
func heldBy(d paths.Dirs, project string, st StatusReport, agents []morning.Agent) {
	holding, err := observe.Holds(d, project)
	if err != nil {
		return
	}
	why := map[string]string{}
	for _, a := range st.Agents {
		why[a.Name] = a.Why
	}
	for i := range agents {
		a := &agents[i]
		if a.State != contract.Queued {
			continue
		}
		if reason, ok := holding(a.Name); ok {
			a.HeldBy, a.Why = guardcontract.HoldGuard(reason), why[a.Name]
		}
	}
}

// engineIsDown is whether the Engine is down, not merely slow or unread.
func engineIsDown(ctx context.Context, d paths.Dirs) bool {
	return EngineDoor != nil && d.State != "" && errors.Is(EngineDoor(d.State).Up(ctx), spec.ErrEngineDown)
}

// WatchRound is one round of the watch: every agent's findings now, each told to its lead and, where
// the roster's [notify] routes it, to the operator through n, once per episode as the fleet's notices
// remember, so a long wait is not told again each round. The reconcile calls it on its timer; nothing else
// does, and never the hook.
func WatchRound(ctx context.Context, d paths.Dirs, file string, n spec.Notifier, now time.Time) ([]watch.Sent, error) {
	f, err := rostertree.LoadRoster(d, file)
	if err != nil {
		return nil, err
	}
	st, code := ReadStatus(ctx, d, f.Path())
	sent, _, err := watchRound(ctx, f, roundStatus{report: st, ok: code == 0}, n, now, nil)
	return sent, err
}

// roundStatus is the status a watch round reads, and whether it read:
// unread where ok is false.
type roundStatus struct {
	report StatusReport
	ok     bool
	// from is when the fleet's loop began, zero for a round of no loop: a
	// run that ended before it is told to nobody.
	from time.Time
	// judged is the loop's judged checks, nil for a round of no loop.
	judged judgedChecks
}

// watchRound is WatchRound on the status rs: the watch hands it the status
// its plan was read from, so a round derives the fleet once. What it
// gathered comes back with it: the worker sets its timers from its clocks.
func watchRound(ctx context.Context, f *roster.Formation, rs roundStatus, n spec.Notifier, now time.Time, extra []watch.Finding) ([]watch.Sent, fleet, error) {
	st := rs.report
	g := watchGather(ctx, f, st, rs.ok, rs.from, now)
	rs.judged.forget(now.Add(-24 * time.Hour))
	sendChecks(ctx, f, st.dirs, g.checks, rs.judged, now)
	sent, err := loop.Watch(ctx, st.dirs, f.Project, append(append(g.findings, extra...), budgetFindings(ctx, st)...), loop.Outside{Notifier: n, Waits: engineKept(st.dirs.State), Events: engineEvents(st.dirs.State), Notices: engineNotices(st.dirs.State), Notify: f.Notify, Unattended: lifecycle.Unattended(f, st.dirs, now, phaseSource), ContextUnread: g.contextUnread, QuietUnread: g.quietUnread}, now)
	return sent, g, err
}

// watchGather is what a watch round reads of f: the last day's events by
// agent, which the Engine's kept reader holds once and reads past its last
// row (statusread.WiredSplit), and no run log. The watch tells findings
// alone, and the run logs are the morning report's: read each round, they
// cost a fetch, a listing and a show of each day's file, a share of a round
// that grew with the fleet's history.
func watchGather(ctx context.Context, f *roster.Formation, st StatusReport, ok bool, from, now time.Time) fleet {
	before := statusread.ReadUnsent(st.dirs.State, f.Project, now)                                   // listed before the events: settled
	split, err := statusread.WiredSplit(st.dirs, f.Project, now.Add(-24*time.Hour), now, watch.Pare) //nolint:contextcheck // the EventSource port takes no context; each read bounds its own wait
	g := gatherFleet(ctx, f, st, ok, window{read: event.Read{Unread: split.Unread, Behind: split.Behind}, byAgent: split.ByAgent, err: err, from: from}, now)
	for i := range g.checks {
		g.checks[i].before = before
	}
	return g
}

// reportGather is what the morning report reads of f: gatherFleet's, on
// the events from since read whole, as a command reads them once, and the
// run logs from since.
func reportGather(ctx context.Context, f *roster.Formation, st StatusReport, ok bool, since, now time.Time) fleet {
	ev, err := statusread.Wired(st.dirs, f.Project, since, now)
	g := gatherFleet(ctx, f, st, ok, window{read: ev, byAgent: statusread.SplitByAgent(ev.Events), err: err}, now)
	g.events = ev
	g.logs, g.logsErr = readLogs(ctx, f, since, runlogs.SourceWith(st.dirs, gitread.DefaultBranch{}))
	return g
}

// window is the events gatherFleet reads: what could not be read of them in
// read, which the report also reads whole, each agent's own in byAgent, and
// err where they could not be asked for.
type window struct {
	read    event.Read
	byAgent map[string][]spec.SpoolEvent
	err     error
	from    time.Time // as roundStatus.from
}

// fleet is what the report and the watch read.
type fleet struct {
	agents    []morning.Agent
	events    event.Read
	eventsErr string
	logs      map[string]string
	logsErr   []string
	findings  []watch.Finding
	unread    []string
	// clocks is when each agent's findings come due on their own
	// (watch.Clocks, watch.IdleClocks), and when its oldest held note runs out
	clocks []spec.Clocked
	// checks is each agent's one-shot checks that have come due (sendChecks)
	checks []dueCheck
	// heard is each agent's last event's time, no entry for none read
	heard map[string]time.Time
	// contextUnread is the running agents whose context was not read, which
	// is not one read and low, and the agents whose state was not read
	contextUnread map[string]bool
	// quietUnread is the idle agents whose folder the round left unread
	quietUnread map[string]bool
}

// gatherFleet is what the report and the watch read of f, with st its
// status, unread where ok is false: no run log, which only the report reads
// (reportGather). The agents' bindings and held notes are each read in one
// list.
func gatherFleet(ctx context.Context, f *roster.Formation, st StatusReport, ok bool, w window, now time.Time) fleet {
	var g fleet
	ctx = bound.Cached(ctx, st.dirs, f.Project) // every agent's binding from one list, not a call an agent
	defer inbox.ReadOnce(st.dirs, f.Project)()  // and every agent's held notes
	byName := map[string]AgentStatus{}
	if !ok {
		g.unread = append(g.unread, "the session list: every agent's state is unknown")
	}
	for _, a := range st.Agents {
		byName[a.Name] = a
	}
	if w.err != nil {
		g.eventsErr = w.err.Error()
	}
	g.unread = append(append(g.unread, w.read.Behind...), w.read.Unread...) // each Unread line names the event rows
	mc, _ := machineConfig(st.dirs)                                         //nolint:errcheck // no machine.toml: the defaults
	r := newFleetRound(st.dirs, f, mc, w, now)
	r.put = holdsOf(st.dirs, f.Project).PutDown() //nolint:contextcheck // the holds' calls bound their own wait; unread holds date nothing, the lead's own idle stands
	for _, a := range f.Agents {
		g.gatherAgent(ctx, r, a, byName[a.Name])
	}
	stalled := append(g.findings, jobRunFindings(ctx, st.dirs, f, mc.Jobs, w.from, now)...)
	g.findings, g.quietUnread = watch.Quiet(ctx, f, r.watchAgents, watch.QuietReads{Dirs: st.dirs, Git: GitRead, Of: st.of, After: mc.Notify.QuietDuration(), Now: now}, stalled)
	g.unread = append(g.unread, r.jobsUnread...)
	g.assessLeads(st.dirs, f, byName, r.watchAgents, r.members, now)
	return g
}

// fleetRound is what gatherFleet reads once for every agent: the machine's
// thresholds, the events by agent and whether any went unread, the jobs
// held and the disk waits, when each agent was put down, and what each
// agent's gathering leaves for the fleet's own findings, its watch.Agent
// and its watch.Member.
type fleetRound struct {
	dirs         paths.Dirs
	f            *roster.Formation
	now          time.Time
	th           watch.Thresholds
	quiet        time.Duration // quiet_after
	eventsUnread bool
	byAgent      map[string][]spec.SpoolEvent
	held         map[string]int
	onDisk       map[string]bool
	jobsUnread   []string
	put          map[string]time.Time
	watchAgents  map[string]watch.Agent
	members      map[string]watch.Member
}

// newFleetRound reads, for f under d at now, what every agent's gathering
// shares: mc's thresholds, w's events and the jobs; gatherFleet adds the
// holds.
func newFleetRound(d paths.Dirs, f *roster.Formation, mc roster.Machine, w window, now time.Time) *fleetRound {
	stall, wait := mc.Notify.Durations()
	r := &fleetRound{
		dirs: d, f: f, now: now,
		th:           watch.Thresholds{StallAfter: stall, WaitAfter: wait, HeldAfter: mc.Notify.HeldDuration(), RetryGap: mc.Notify.RetryGapDuration(), Retries: mc.Notify.RetryCount(), ResumeAfter: mc.Notify.ResumeAfterDuration()},
		quiet:        mc.Notify.QuietDuration(),
		eventsUnread: w.err != nil || len(w.read.Unread) > 0,
		byAgent:      w.byAgent,
		watchAgents:  map[string]watch.Agent{},
		members:      map[string]watch.Member{},
	}
	r.held, r.onDisk, r.jobsUnread = jobs.AgentsHolding(d, f.Project, mc.JobSlots())
	return r
}

// gatherAgent adds agent a, with s its status, to g: its line in the
// report, its findings and when it next comes due, and leaves its
// watch.Agent and watch.Member in r for the fleet's own findings.
func (g *fleet) gatherAgent(ctx context.Context, r *fleetRound, a roster.Agent, s AgentStatus) {
	ra := reportAgent(a, s)
	session := s.Session
	if b, berr := bound.Read(ctx, r.dirs, r.f.Project, a.Name); berr == nil && session == "" {
		session = b.SessionID
	}
	g.agents = append(g.agents, ra)
	wa := watch.Agent{EventsUnread: r.eventsUnread, Name: a.Name, Kind: a.Role, Parent: a.Parent(), State: ra.State, Note: s.Note, Session: session, Started: cmp.Or(s.started, s.began), IdleSince: s.idleSince, LimitUntil: s.limitUntil, ContextPast: s.ContextRise.PastSince(), PastShare: s.ContextRise.PastShare(s.Context, s.ContextLimit), WarnShare: s.ContextRise.WarnShare(), ContextWords: read.ContextText(s.Context, s.ContextLimit, s.ContextRise)}
	wa.PastLimit = s.Context != nil && s.ContextLimit > 0 && *s.Context >= s.ContextLimit
	wa.ContextUnread, wa.RiseUnread = s.Context == nil, s.ContextRise != nil && s.ContextRise.Unread
	// an agent known to be down has no climb to keep open; one whose state
	// was not read may be running
	if wa.ClimbUnread() {
		if g.contextUnread == nil {
			g.contextUnread = map[string]bool{}
		}
		g.contextUnread[a.Name] = true
	}
	wa.ContextLeft, wa.LeftRead = read.ContextLeft(s.Context, s.ContextLimit, s.ContextRise)
	w, werr := inbox.WaitingFor(r.dirs, r.f.Project, a.Name) // one read of the inbox: Pending is its count, nil below when unread
	wa.Inbox = &w.N
	wa.Jobs, wa.JobsUnread, wa.DiskWait = r.held[a.Name], len(r.jobsUnread) > 0, r.onDisk[a.Name]
	member := watch.Member{Name: a.Name}
	member.Standing, member.Since = watch.Standing(s.Note, contract.State(s.State), s.idleSince, r.put[a.Name])
	member.Held, member.HeldUnread, member.HeldSince = w.N, werr != nil, w.Since
	if werr != nil {
		member.Held, wa.Inbox = 0, nil // unread: neither none nor a count
	}
	r.members[a.Name], r.watchAgents[a.Name] = member, wa
	if werr == nil {
		wa.Held, wa.HeldSince, wa.HeldFrom = w.N, w.Since, onRoster(r.f, w.From)
	}
	g.findings = append(g.findings, watch.Assess(wa, r.byAgent[a.Name], r.now, r.th)...)
	g.clocks = append(append(g.clocks, watch.Clocks(wa, r.byAgent[a.Name], r.now, r.th)...), watch.IdleClocks(wa, r.quiet, 0, r.now)...)
	if !r.eventsUnread {
		g.gatherChecks(a.Name, r.byAgent[a.Name], r.now)
	}
	if ttl, ok := r.f.HeldNoteLimit(); ok && wa.Held > 0 && wa.HeldSince.Add(ttl).After(r.now) {
		g.clocks = append(g.clocks, spec.Clocked{Agent: a.Name, Rule: spec.ClockNote, Ref: "held_note_ttl", At: wa.HeldSince.Add(ttl), Why: a.Name + " has held a note for held_note_ttl"})
	}
	if n := len(r.byAgent[a.Name]); n > 0 {
		if g.heard == nil {
			g.heard = map[string]time.Time{}
		}
		g.heard[a.Name] = r.byAgent[a.Name][n-1].TS
	}
}

// reportAgent is agent a's line in the report, with s its status: its
// state, unknown where none was read, and the fields of its config that
// changed.
func reportAgent(a roster.Agent, s AgentStatus) morning.Agent {
	ra := morning.Agent{Name: a.Name, Kind: a.Role, Parent: a.Parent(), State: contract.State(s.State), Note: s.Note}
	if ra.State == "" {
		ra.State = contract.Unknown
	}
	if s.Config != nil && s.Config.Changed() {
		ra.ConfigFields = s.Config.Fields()
		if len(ra.ConfigFields) == 0 {
			ra.ConfigFields = []string{"fields unread"}
		}
	}
	return ra
}

// onRoster is the names in from that f's roster holds, in their order.
func onRoster(f *roster.Formation, from []string) []string {
	var out []string
	for _, name := range from {
		if _, ok := f.Agent(name); ok {
			out = append(out, name)
		}
	}
	return out
}

// assessLeads adds, for each agent whose idle_notice_after the roster sets, the
// finding that it idles at its prompt: a lead while its team stands down, any other with nothing waiting in its inbox. It says what it
// could not read: the config, an idle time, an inbox.
func (g *fleet) assessLeads(d paths.Dirs, f *roster.Formation, byName map[string]AgentStatus, watchAgents map[string]watch.Agent, members map[string]watch.Member, now time.Time) {
	mf, _ := machine.ConfigPath(d)                                                          //nolint:errcheck // no machine.toml is no machine level
	t, err := rostertree.LoadKept(rostertree.Paths{Roster: f.Path(), Machine: mf, Dirs: d}) // the round's own kept tree: nothing here changes it
	if err != nil {
		g.unread = append(g.unread, "idle_notice_after: the roster's config could not be read: "+err.Error())
		return
	}
	for _, agent := range f.Agents {
		var team []watch.Member
		for _, a := range f.Agents {
			if a.Parent() == agent.Name {
				team = append(team, members[a.Name])
			}
		}
		e, err := t.Peek(agent.Name)
		if err != nil {
			continue
		}
		after, ok := roster.ParseDuration(e.IdleNoticeAfter)
		if !ok {
			continue
		}
		g.clocks = append(g.clocks, watch.IdleClocks(watchAgents[agent.Name], 0, after, now)...)
		assess := func() ([]watch.Finding, []string) {
			if len(team) == 0 {
				return watch.AssessIdle(watchAgents[agent.Name], byName[agent.Name].idleSince, now, after)
			}
			return watch.AssessLead(watchAgents[agent.Name], byName[agent.Name].idleSince, team, now, after)
		}
		found, unread := assess()
		g.findings = append(g.findings, found...)
		g.unread = append(g.unread, unread...)
	}
}

func machineConfig(d paths.Dirs) (roster.Machine, error) {
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return roster.Machine{}, err
	}
	return rostertree.ReadMachine(mf)
}

// fieldsOf is the changed fields between two stored configs of an agent.
func fieldsOf(ctx context.Context, d paths.Dirs, project string) func(agent, from, to string) []string {
	return func(agent, from, to string) []string {
		old, err1 := startconfig.Stored(ctx, d, project, agent, from)
		now, err2 := startconfig.Stored(ctx, d, project, agent, to)
		if err1 != nil || err2 != nil {
			return nil
		}
		d := roster.Drift{Started: from, Now: to, Changes: roster.Diff(old, now)}
		return d.Fields()
	}
}

// readLogs are the run logs from the day before since on (runlogs.ReadAll).
func readLogs(ctx context.Context, f *roster.Formation, since time.Time, open func(*roster.Formation, roster.Runs) (runlog.Source, error)) (map[string]string, []string) {
	return runlogs.ReadAll(ctx, f, since, open)
}

// ParseSince is --since: "18:00" (the last such time before now), a
// duration such as 12h, a date, or a date and time. Empty is 18:00.
func ParseSince(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		s = "18:00"
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	if t, err := time.ParseInLocation("15:04", s, now.Location()); err == nil {
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !at.Before(now) {
			at = at.AddDate(0, 0, -1)
		}
		return at, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			if t.After(now) {
				return time.Time{}, fmt.Errorf("--since %s is after now", s)
			}
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("--since %q is not a time like 18:00, 12h or 2026-10-20T18:00", s)
}
