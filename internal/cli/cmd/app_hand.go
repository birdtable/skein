package cmd

// What the app starts and pauses agents through: skein's own commands, run as
// a person types them, their words read back and not printed over the screen.
// What a start would meet is the start's own dry run, so the app never weighs
// a guard itself (R4).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/initfleet"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/guard"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// actWithin is the longest a start or a pause the app runs may take: a start
// may make a worktree and wait for the fleet's turn.
const actWithin = 10 * time.Minute

// within is the longest args may take: a fleet's stop waits for its agents
// first, for as long as DefaultStopWait, and closes them after.
func within(args []string) time.Duration {
	if line := names.Argv(names.Down); len(args) >= len(line) && slices.Equal(args[:len(line)], line) {
		return DefaultStopWait + actWithin
	}
	return actWithin
}

// ranSelf is a run of skein's own command: what it wrote and its exit.
type ranSelf func(ctx context.Context, args []string, within time.Duration) (stdout, stderr string, code int, err error)

// runSelf runs this binary.
func runSelf(ctx context.Context, args []string, within time.Duration) (stdout, stderr string, code int, err error) {
	self, err := os.Executable()
	if err != nil {
		return "", "", -1, err
	}
	return proc.Self(ctx, self, args, within)
}

// appHand is the app's hand over the fleets s reads.
type appHand struct {
	s   *appSource
	run ranSelf
	// open is the agents open in every fleet, for the names a stop leaves out.
	open func(ctx context.Context) ([]tui.OpenAgent, error)
}

// handFor is the app's hand, for a person alone: in an agent's session, and
// under --dry-run, it is none, and the app shows each command and runs
// nothing.
func handFor(s *appSource, agent string, run ranSelf) tui.Hand {
	if agent != "" || ui.Run.DryRun {
		return nil
	}
	return appHand{s: s, run: run, open: s.openAgents}
}

// makerFor is what the app makes a new fleet with, for a person whose folders
// are d: a name another fleet here has is refused before a write, and so is
// one that could not be read, since the app starts no Engine. Its machine steps are run by skein's own fleet init. None under --dry-run, since a new fleet is files written.
func makerFor(d paths.Dirs, run ranSelf) tui.FleetMaker {
	if ui.Run.DryRun {
		return nil
	}
	return initfleet.Maker{Home: d.Home, RepoAt: repoAt, Commits: commitsHere(), Look: func(ctx context.Context) (initfleet.Tool, []initfleet.Tool) {
		return toolsHere(ctx, d)
	}, RosterOf: func(name string) (string, error) {
		e, ok, err := registry.Lookup(d, name)
		if err == nil && !ok {
			err = errors.New("skein's list no longer has it")
		}
		return e.File, err
	}, Free: func(name, roster string) error { return freeInApp(d, name, resolved(roster)) }, Ready: func(ctx context.Context, roster string) error {
		did := appHand{run: run}.Run(ctx, names.Argv(names.Init, roster))
		if !did.OK {
			return errors.New(did.Says)
		}
		return nil
	}}
}

// freeInApp is nameFree for the app: it reads the registry and starts no
// Engine, whose lines would be printed over the screen.
func freeInApp(d paths.Dirs, name, roster string) error {
	e, ok, err := registry.Lookup(d, name)
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		return fmt.Errorf("the Engine isn't running, so whether another fleet here is called %s is not known: run %s first", name, names.Tool+" "+names.EngineStart)
	case err != nil:
		return fmt.Errorf("whether another fleet here is called %s could not be read: %w", name, err)
	case ok:
		return nameTaken(e, roster)
	}
	return nil
}

// asAsked is args with the --quiet the app itself was given, before any --.
func asAsked(args []string) []string {
	if !ui.Run.Quiet {
		return args
	}
	at := slices.Index(args, "--")
	if at < 0 {
		at = len(args)
	}
	return slices.Insert(slices.Clone(args), at, "--quiet")
}

// Run runs skein with args and says how it ended. One that was cut off, or
// failed with no word of why, may have done what it was asked first: unsure,
// never a plain no.
func (h appHand) Run(ctx context.Context, args []string) tui.Did {
	command := args[:min(2, len(args))] // a noun and its verb, the agent after them
	line, began := asAsked(args), time.Now()
	if saysPerAgent(args) {
		line = append(line, "--json")
	}
	out, errs, code, err := h.run(ctx, line, within(args))
	var agents []tui.AgentDid
	if saysPerAgent(args) {
		agents, out, errs = h.perAgent(out, errs, began)
	}
	if code < 0 || err != nil && code == 0 {
		why := "it was ended"
		if err != nil {
			why = err.Error()
		}
		return tui.Did{Unsure: true, Says: "skein " + strings.Join(command, " ") + " did not finish: " + why}
	}
	says, unsure := endedWords(out, errs, code)
	queued := ""
	if len(args) > len(command) {
		queued = queuedWords(out+errs, args[len(command)]) // --json says its lines on stderr
	}
	if code == 0 && queued != "" {
		return tui.Did{Queued: true, Says: queued}
	}
	if kept := keptUpWords(out, args[len(command):]); code == ending.Code(ending.Refused) && kept != "" {
		says = kept
	}
	return tui.Did{OK: code == 0, Says: says, Unsure: unsure, Agents: agents}
}

// endedWords is a run's own word of how it ended with code, and whether it may
// have done what it was asked all the same.
func endedWords(out, errs string, code int) (says string, unsure bool) {
	silent := strings.TrimSpace(out+errs) == ""
	says, unsure = closingLine(out, errs), code == ending.Code(ending.NotReady) || code != 0 && silent
	if why := failedWith(errs); code != 0 && why != "" {
		says = why
		if strings.Contains(why, proc.NoWayOut) { // nothing was started there, for sure
			says, unsure = "this terminal can't start it. Open a new one from the Start menu and run "+reasons.StartEngine()+".", false
		}
	}
	if strings.HasPrefix(says, "the Engine was not stopped") { // a refusal, whatever its code
		unsure = false
	}
	return says, unsure
}

// perAgent is how each agent of a start or a stop that began at began ended,
// with what is left to say of the run: out and errs as they are where the run
// answered with none.
func (h appHand) perAgent(out, errs string, began time.Time) (agents []tui.AgentDid, said, failed string) {
	fleet, agents, ok := startAnswer(out)
	if !ok {
		return nil, out, errs
	}
	if h.s != nil {
		whysOf(agents, startedWhys(h.s)(fleet, began), began)
	}
	return agents, "", wordsOf(errs)
}

// Pausable is what the Engine's stop would pause first, from that stop's own
// dry run: the parks it lists, or why it would make none. Where they are fewer
// than the open agents, those it lists no park of are read by name: a fleet
// never handed to the Engine is none of the stop's.
func (h appHand) Pausable(ctx context.Context, open int) tui.Pausable {
	out, errs, code, err := h.run(ctx, names.Argv(names.EngineStop, "--pause-first", "--dry-run"), time.Minute)
	if err != nil && code <= 0 {
		return tui.Pausable{Why: "who can be paused couldn't be read: " + err.Error()}
	}
	if code != 0 {
		says := closingLine(out, errs)
		for _, open := range []string{"the Engine was not stopped, and no agent was paused: ", "the Engine was not stopped: "} {
			says = strings.TrimPrefix(says, open)
		}
		return tui.Pausable{Why: says}
	}
	parks := map[tui.OpenAgent]bool{}
	for l := range strings.Lines(out) {
		if f := strings.Fields(l); len(f) > 3 && f[0] == "would" && f[1] == pauseVerb {
			fleet, _, _ := strings.Cut(f[3], "'s")
			parks[tui.OpenAgent{Name: f[2], Fleet: fleet}] = true
		}
	}
	can := tui.Pausable{N: len(parks)}
	if can.N >= open || h.open == nil {
		return can
	}
	if all, err := h.open(ctx); err == nil { // unread, the count alone is said
		can.Left = slices.DeleteFunc(all, func(a tui.OpenAgent) bool { return parks[a] })
	}
	return can
}

// openAgents is every agent with a session open, by its fleet, or an error
// where one fleet's can't be read: a list with some left out reads as all.
func (s *appSource) openAgents(ctx context.Context) ([]tui.OpenAgent, error) {
	rd, err := s.reader()
	if err != nil {
		return nil, err
	}
	projects, err := s.projects()
	if err != nil {
		return nil, err
	}
	var out []tui.OpenAgent
	for _, p := range projects {
		if p.Formation == nil {
			continue
		}
		snap, err := rd.Snapshot(ctx, p.Name, time.Time{})
		if err != nil {
			return nil, err
		}
		out = append(out, openOf(p.Name, snap.Agents)...)
	}
	return out, nil
}

// openOf is fleet's declared agents that are open, as the counts take them.
func openOf(fleet string, agents []api.Agent) []tui.OpenAgent {
	var out []tui.OpenAgent
	for _, a := range agents {
		if g, _ := contract.GroupOf(contract.State(a.State)); a.Kind == declaredKind && g == contract.GroupRunning {
			out = append(out, tui.OpenAgent{Name: a.Name, Fleet: fleet})
		}
	}
	return out
}

// failedWith is the last failure a command said on stderr, "" for none: what
// it stopped on, where stdout ends on the step it was at. Warnings beside it
// are no reason.
func failedWith(errs string) string {
	const opens = "error: "
	why, in := "", false
	for l := range strings.Lines(errs) {
		l = strings.TrimRight(l, "\r\n")
		if rest, ok := strings.CutPrefix(l, opens); ok {
			why, in = rest, true
		} else if rest, ok := strings.CutPrefix(l, strings.Repeat(" ", len(opens))); ok && in {
			why += " " + strings.TrimSpace(rest)
		} else {
			in = false
		}
	}
	return strings.TrimSpace(why)
}

// queuedWords is the line of out that says agent's start is queued, "" where
// none does: queuedStart prints it, and rows under it.
func queuedWords(out, agent string) string {
	for l := range strings.Lines(out) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), agent+"   queued"); ok {
			return agent + " is queued" + rest
		}
	}
	return ""
}

// keptUpWords is why a refused stop of the first of agents left it up, from the
// line that says so: the lines after it are commands to type. "" for none.
func keptUpWords(out string, agents []string) string {
	for l := range strings.Lines(out) {
		if len(agents) == 0 {
			break
		}
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), agents[0]+"   not stopped: "); ok {
			return rest
		}
	}
	return ""
}

// closingLine is a command's last line without the word it opens on, from
// what it printed, else from its errors.
func closingLine(out, errs string) string {
	text := cmp.Or(strings.TrimSpace(out), strings.TrimSpace(errs))
	last := strings.TrimSpace(text[strings.LastIndex(text, "\n")+1:])
	if word, rest, ok := strings.Cut(last, "  "); ok && (!strings.Contains(word, " ") || word == ending.NotReady) {
		last = strings.TrimSpace(rest)
	}
	return cmp.Or(last, "it said nothing of why")
}

// Hold is what a start of agent in fleet would meet, from the start's own
// dry run, with the agents whose pause would make room for it.
func (h appHand) Hold(ctx context.Context, fleet, agent string) tui.Hold {
	out := tui.Hold{Agent: agent, At: time.Now()}
	stdout, errs, code, err := h.run(ctx, names.Argv(names.Start, agent, "--fleet", fleet, "--dry-run", "--json"), time.Minute)
	if err != nil && code <= 0 {
		out.Unread = err.Error()
		return out
	}
	p, err := planIn(stdout, errs)
	if err != nil {
		out.Unread = err.Error()
		return out
	}
	a, ok := actionFor(p, agent)
	if !ok {
		out.Unread = "the plan names no step for it"
		return out
	}
	f, agents, err := h.fleet(ctx, fleet)
	var want domainroster.Agent
	if f != nil {
		want, _ = f.Agent(agent)
	}
	holdOf(&out, fleet, want, a)
	switch {
	case len(out.Limits) == 0:
	case err != nil:
		out.IdleWhy = err.Error()
	default:
		out.Idle = idleFor(a.Guard, agent, f, agents)
	}
	return out
}

// reasonMark opens a failed run's last line on stderr.
const reasonMark = "reason: "

// planIn is the plan a start's dry run answered with in --json, or an error
// in the words of a run that made none: its failure, else its closing line,
// which --json puts on stderr above the reason line.
func planIn(stdout, errs string) (plan.Plan, error) {
	var doc struct{ Plan *plan.Plan }
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		return plan.Plan{}, errors.New(closingLine(stdout, errs))
	}
	if doc.Plan != nil {
		return *doc.Plan, nil
	}
	said, _, _ := strings.Cut(errs, "\n"+reasonMark)
	return plan.Plan{}, errors.New(cmp.Or(failedWith(errs), closingLine(said, "")))
}

// fleet is fleet's roster and its agents as read now.
func (h appHand) fleet(ctx context.Context, fleet string) (*domainroster.Formation, []api.Agent, error) {
	rd, err := h.s.reader()
	if err != nil {
		return nil, nil, err
	}
	snap, err := rd.Snapshot(ctx, fleet, time.Time{})
	if err != nil {
		return nil, nil, err
	}
	projects, err := h.s.projects()
	if err != nil {
		return nil, nil, err
	}
	for _, p := range projects {
		if p.Name == fleet && p.Formation != nil {
			return p.Formation, snap.Agents, nil
		}
	}
	return nil, nil, errors.New("its roster was not read")
}

// holdOf puts what a says of its start in out: that it starts, or what holds
// it, the full limit first, then the other of the fleet's cap and this
// computer's. want is the agent as the roster declares it.
func holdOf(out *tui.Hold, fleet string, want domainroster.Agent, a plan.Action) {
	switch {
	case a.Starts():
		out.Starts, out.Resumes = true, a.Do != plan.Start
		return
	case a.Do == plan.Leave:
		out.Why = "it needs no start: " + a.Reason
		return
	}
	out.Queues, out.Why = a.Do == plan.Queued || a.Do == plan.Wait, a.Reason
	of := map[string]string{guard.NameCap: fleet, guard.NameShare: want.Team, guard.NameKind: a.Kind, guard.NameMachine: ""}
	if _, counted := of[a.Guard]; !counted || !out.Queues {
		return
	}
	limit := func(name string) (tui.Limit, bool) {
		for _, v := range a.Verdicts {
			if v.Guard != name {
				continue
			}
			l := tui.Limit{Guard: name, Of: of[name], Full: v.Refused && v.Level != nil, Unread: v.Unread}
			if v.Level != nil {
				l.Used, l.Max, l.Kept = v.Level.Used, v.Level.Max, v.Level.Kept
			}
			return l, v.Unread || v.Level != nil
		}
		return tui.Limit{}, false
	}
	full, ok := limit(a.Guard)
	if !ok || !full.Full {
		return // a count not read holds it, which its reason says
	}
	out.Limits = append(out.Limits, full)
	other := guard.NameMachine
	if a.Guard == guard.NameMachine {
		other = guard.NameCap
	}
	if l, ok := limit(other); ok {
		out.Limits = append(out.Limits, l)
	}
}

// idleFor is f's agents idle at their prompt whose pause makes room for
// agent, held by the guard named by, the shortest idle first. Left out, as a
// round's own pauses leave them out, are an agent at the top and a lead with
// an agent up or queued under it.
func idleFor(by, agent string, f *domainroster.Formation, agents []api.Agent) []tui.Idle {
	want, _ := f.Agent(agent)
	leads := leadsOver(agents)
	var out []tui.Idle
	for _, a := range agents {
		has, declared := f.Agent(a.Name)
		if !declared || a.Name == agent || contract.State(a.State) != contract.Idle || a.Lead() == "" || leads[a.Name] {
			continue
		}
		if freesRoom(by, has, want) {
			out = append(out, tui.Idle{Name: a.Name, Since: a.Since})
		}
	}
	since := func(i tui.Idle) time.Time {
		if i.Since == nil {
			return time.Time{}
		}
		return *i.Since
	}
	slices.SortStableFunc(out, func(a, b tui.Idle) int { return shortestIdle(since(a), since(b)) })
	return out
}

// leadsOver is every agent with one up or queued under it, at any depth.
func leadsOver(agents []api.Agent) map[string]bool {
	leads, lead := map[string]bool{}, map[string]string{}
	for _, a := range agents {
		lead[a.Name] = a.Lead()
	}
	for _, a := range agents {
		if s := a.Standing(); s != api.StandingRunning && s != api.StandingQueued {
			continue
		}
		for up := a.Lead(); up != "" && !leads[up]; up = lead[up] {
			leads[up] = true
		}
	}
	return leads
}

// freesRoom is whether a pause of has makes room for want under the guard
// named by: any agent's for the cap and the machine, its team's for a share,
// its kind's for a kind's max. No pause is sure to free enough memory, and
// none frees another guard.
func freesRoom(by string, has, want domainroster.Agent) bool {
	switch by {
	case guard.NameCap, guard.NameMachine:
		return true
	case guard.NameShare:
		return has.Team == want.Team
	case guard.NameKind:
		return has.Role == want.Role
	}
	return false
}
