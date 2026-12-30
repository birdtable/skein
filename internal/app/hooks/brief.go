package hooks

// The brief (D25, #942): Gather reads what a session start tells the agent,
// its effective config, the phase and the run logs' NOW line, and
// domain/brief renders it under the runtime's cap. The reads below the
// application come through Deps: the phase's source, the run log (RunLog),
// the branch, the instruction files (ReadFile) and the clones' fetch
// failures (FetchFailed), which the edge fills (internal/hook).

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/warm"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/domain/phase"
	"github.com/birdtable/skein/internal/formation"
)

// Brief is agent's brief, from its effective config and what the
// phase and the run logs say now, at the roster's [brief] max_chars. A part
// that can't be read is said to be unread; an agent the roster lacks gets
// nothing.
func Brief(ctx context.Context, p *Project, agent string, d Deps) string {
	in, ok := Gather(ctx, p, agent, d)
	if !ok {
		return ""
	}
	return brief.Capped(in, p.Tree.Formation.BriefMaxChars()).Text
}

// briefFetch is the most the brief's phase fetch may take of the SessionStart
// hook's hookask.TimeoutBrief: the rest is left for a loaded machine to
// start the hook, read the roster and write the answer.
const briefFetch = 8 * time.Second

// Gather is the brief's input for agent.
func Gather(ctx context.Context, p *Project, agent string, d Deps) (brief.Input, bool) {
	if p == nil || p.Tree == nil {
		return brief.Input{}, false
	}
	f := p.Tree.Formation
	a, ok := f.Agent(agent)
	if !ok {
		return brief.Input{}, false
	}
	e, err := p.Tree.Resolve(agent)
	if err != nil {
		return brief.Input{}, false
	}
	in := brief.Input{Agent: a.Name, Kind: a.Role, Team: a.Team, Summary: e.Summary, Card: a.Card,
		Chain: chain(f, a), Inbound: e.Inbound, MessageMax: e.MessageLimit(), MessageWindow: e.MessageSpan(), MessageCeiling: e.MessageStop(), AddDirs: e.AddDirs, MayAsk: true,
		NoPerson: f.Notify.TellsNoPerson()}
	// The folders as the launch passed them to --add-dir; as written when
	// home can't be read, which the launch then refused.
	if dirs, err := f.AddDirs(d.Dirs, e.AddDirs); err == nil {
		in.AddDirs = dirs
	}
	in.Lead = in.Chain[0]
	if in.Lead == formation.Operator {
		in.Lead = "the operator"
	}
	for _, k := range f.Children(a.Name) {
		in.Reports = append(in.Reports, k.Name)
	}
	readPhase(ctx, f, a, e.AskMode, d, &in)
	if dir, err := d.Dirs.Scratch(f.Project, a.Name); err == nil {
		in.Scratch = dir
	}
	if dir, err := f.AgentDir(d.Dirs, a); err == nil {
		in.Worktree = dir
		if d.Branch != nil {
			in.Branch = d.Branch(ctx, dir)
		}
		if step := f.RepoSetup(a.Repo); step != nil {
			in.Setup = warm.Need(warm.Seat{Dirs: d.Dirs, Project: f.Project, Agent: a.Name, Repo: a.Repo}, dir, warm.Step(*step))
		}
	}
	runLog(ctx, f, a, d, &in)
	in.Sync = fetchFailures(d, f)
	for _, ins := range e.Instructions {
		in.Instructions = append(in.Instructions, readInstruction(d, brief.Instruction{Level: ins.Level, Path: ins.Path, File: ins.File}))
	}
	if a.Card != "" {
		in.RoleCard = roleCard(d, p.Tree.Dir(), a.Card, in.Instructions)
	}
	return in, true
}

// readPhase fills the phase line, what it allows and whether a may ask a
// person, or has its question recorded under its own ask mode, mode, from
// d.Phase: none leaves them as they are.
func readPhase(ctx context.Context, f *formation.Formation, a formation.Agent, mode string, d Deps, in *brief.Input) {
	if d.Phase == nil {
		return
	}
	now := d.Now
	if now == nil {
		now = time.Now
	}
	r := phase.Reading{}
	if src, err := d.Phase(f); err == nil {
		// The brief hook has 20 seconds: its fetch gets 8, once, and a
		// stale phase serves.
		fctx, cancel := context.WithTimeout(ctx, briefFetch)
		r = observe.Phase(fctx, f, src, observe.PhaseOptions{Fetch: true, TakeStale: true, Now: now, Dirs: d.Dirs})
		cancel()
	} else if f.Phase != nil {
		r = phase.Reading{Configured: true, Err: err}
	}
	in.Phase, in.PhaseAllows = r.Line(), r.Allows()
	in.MayAsk = r.Known() && r.MayAsk(a.Name, a.Role) || !r.Configured
	in.Records = recordsAsk(r, a, mode)
}

// recordsAsk is whether r records a's question, under a's own ask mode,
// mode, rather than letting it wait or refusing it: in an unattended
// state, a question its ask list lets a ask, unless a's ask mode is block,
// or one from an agent with no lead (guard.Ask).
func recordsAsk(r phase.Reading, a formation.Agent, mode string) bool {
	if !r.Unattended() {
		return false
	}
	if r.MayAsk(a.Name, a.Role) {
		return formation.AskModeOf(r.Rules.AskMode, mode) == formation.AskRecord
	}
	return noLead(a)
}

// noLead is whether a reports to no agent: the top of its chain, whose
// question has no lead to go to.
func noLead(a formation.Agent) bool {
	p := a.Parent()
	return p == "" || p == formation.Operator
}

// roleCard is the file the roster's card names, under the roster's folder:
// the instruction already read for it, or read here when an agent file took
// its place among the instructions.
func roleCard(d Deps, dir, card string, ins []brief.Instruction) brief.Instruction {
	for _, x := range ins {
		if x.Path == card {
			return x
		}
	}
	return readInstruction(d, brief.Instruction{Level: "agent", Path: card, File: filepath.Join(dir, card)})
}

// readInstruction is in with its file's text, or Err "could not be read":
// the one read of an instruction file or a role card, through d.ReadFile
// (none reads nothing).
func readInstruction(d Deps, in brief.Instruction) brief.Instruction {
	if d.ReadFile == nil {
		in.Err = "could not be read"
		return in
	}
	if b, err := d.ReadFile(in.File); err != nil {
		in.Err = "could not be read"
	} else {
		in.Text = string(b)
	}
	return in
}

// chain is a's parents up to the operator, guarded against a loop check
// already refuses.
func chain(f *formation.Formation, a formation.Agent) []string {
	var out []string
	for cur := a; len(out) <= len(f.Agents); {
		p := cur.Parent()
		out = append(out, p)
		if p == formation.Operator {
			break
		}
		next, ok := f.Agent(p)
		if !ok || slices.Contains(out[:len(out)-1], p) {
			break
		}
		cur = next
	}
	return out
}

// A RunLog is what the brief says of an agent's run log on the default
// branch: where it was read, the newest log, a note on a stale read, the
// agent's NOW line and where it is, and what could not be read.
type RunLog struct {
	Where, Log, Note, Err, Now, NowErr string
}

// runLog fills the log and NOW lines from the run logs of a's team, read
// through d.RunLog: none reads nothing.
func runLog(ctx context.Context, f *formation.Formation, a formation.Agent, d Deps, in *brief.Input) {
	r, _, ok := f.RunsFor(a.Team)
	if !ok || d.RunLog == nil {
		return
	}
	l := d.RunLog(ctx, f, r, a.Team, a.Name)
	in.LogWhere, in.Log, in.LogNote, in.LogErr, in.Now, in.NowErr = l.Where, l.Log, l.Note, l.Err, l.Now, l.NowErr
}

// fetchFailures are the phase's and the run logs' clones whose last fetch
// failed, as the brief says them, through d.FetchFailed (none says none).
func fetchFailures(d Deps, f *formation.Formation) []string {
	if d.FetchFailed == nil {
		return nil
	}
	var clones []string
	add := func(repo string) {
		if c, err := f.CloneDir(d.Dirs, repo); err == nil && !slices.Contains(clones, c) {
			clones = append(clones, c)
		}
	}
	if f.Phase != nil {
		add(f.Phase.Repo)
	}
	for _, l := range f.RunLogs() {
		add(l.Repo)
	}
	var out []string
	for _, c := range clones {
		if line, ok := d.FetchFailed(c); ok {
			out = append(out, line)
		}
	}
	return out
}
