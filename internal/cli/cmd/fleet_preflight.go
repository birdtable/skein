package cmd

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// inbound is plan.Bypassing, plan.Inbound, plan.NoChannel, plan.NoRoute and plan.CapBelow for fl as read: the mode each
// adopted parent runs in is read off its own transcript by skein-engine,
// since nothing of skein's set it; with no answer each is unread.
func (fl *crew) inbound(ctx context.Context) []string {
	cands, _ := candidates(ctx, fl.Dirs, fl.Roster)
	q := spec.ContextsAsk{Project: fl.Roster.Project, At: time.Now(), Homes: statusread.HomeDirs(fl.Homes)}
	for _, a := range fl.Agents {
		o := fl.World.Observed[a.Name]
		if !o.Adopted {
			continue
		}
		for _, c := range cands {
			if c.Agent == a.Name {
				q.Agents = append(q.Agents, spec.ContextAsk{Agent: a.Name, Dir: c.Dir, Session: o.Session, Binding: c.Binding, Mode: true})
			}
		}
	}
	live := map[string]plan.LiveMode{}
	for name, g := range statusread.Readings(ctx, EngineReads, fl.Dirs.State, q) {
		live[name] = plan.LiveMode{Mode: g.Mode, Unread: g.ModeUnread}
	}
	out := append(plan.Bypassing(fl.Agents), plan.Inbound(fl.Agents, fl.World.Observed, live)...)
	return append(append(append(out, plan.NoChannel(fl.Agents, spec.Channel.Warning(machineOf(fl.Tree.Machine).NotifyURL()), fl.Roster.Notify.TellsNoPerson())...), plan.NoRoute(fl.Agents, machineOf(fl.Tree.Machine).NotifyURL(), fl.Roster.Notify.Routed() || fl.Roster.Notify.TellsNoPerson())...), plan.CapBelow(fl.Roster, machineOf(fl.Tree.Machine).Cap)...)
}

// untrustedStarts is a warning for each start p makes in a folder its home's
// runtime has not trusted: the session would sit at the trust dialog, which
// only a person answers. A worktree takes its main clone's trust, so
// the step is once per clone. A home that was not read says nothing here.
func (fl *crew) untrustedStarts(ctx context.Context, p plan.Plan) []string {
	var out []string
	for _, act := range p.Actions {
		if !act.Starts() || act.Home == "" {
			continue
		}
		i := slices.IndexFunc(fl.Agents, func(a plan.Agent) bool { return a.Name == act.Agent })
		if i < 0 {
			continue
		}
		dir, err := fl.startDir(fl.Agents[i])
		if err != nil {
			continue
		}
		if root := untrustedIn(ctx, GitRead, fl.Homes, act.Home, dir); root != "" {
			out = append(out, plan.UntrustedLine(act, root, fl.writeRefusal(act.Home), fl.trustWrite(act.Home, root), fl.Roster.Trusts())) //nolint:contextcheck // only the runtime is read here: nothing is woken
		}
	}
	return out
}

// adds is what a start of an agent hands the runtime beyond its folder: the
// add_dirs and its scratch, and the root the folder's own trust covers. An
// entry that can't be placed refuses the start itself, in spec.
func (fl *crew) adds(ctx context.Context) func(agent, home string) (root string, dirs []string) {
	return func(agent, home string) (root string, dirs []string) {
		i := slices.IndexFunc(fl.Agents, func(a plan.Agent) bool { return a.Name == agent })
		if i < 0 {
			return "", nil
		}
		dirs, err := fl.Roster.AddDirs(fl.Dirs, fl.Agents[i].Effective.AddDirs)
		if err != nil {
			dirs = nil
		}
		if scratch, err := fl.Dirs.Scratch(fl.Roster.Project, agent); err == nil {
			dirs = append(dirs, scratch)
		}
		if dir, err := fl.startDir(fl.Agents[i]); err == nil {
			root = untrustedIn(ctx, GitRead, fl.Homes, home, dir)
		}
		return root, dirs
	}
}

// trustWrite is the write --apply makes to trust root in the home labelled
// label, as the runtime names it for the plan's line: the key and
// the file, ", setting ... in ...", or "" for a runtime that names none.
func (fl *crew) trustWrite(label, root string) string {
	if n, ok := fl.deps(nil).Runtime.(spec.TrustNamer); ok {
		if w := n.TrustWrite(label, root); w != "" {
			return ", setting " + w
		}
	}
	return ""
}

// homeWrites are the warnings for the writes --apply makes in a start's
// config home before p's starts: the trust of its folder and
// of the directories it adds, and the acceptance of its mode, each named with the file it writes. Every
// plan that reaches plan.Apply's start says them: plan and up, start, run,
// release and a note's wake. It adds what each home lacks that the default
// has, which writes nothing.
func (fl *crew) homeWrites(ctx context.Context, p plan.Plan) []string {
	rt := fl.deps(nil).Runtime //nolint:contextcheck // only the runtime is read here: nothing is woken
	return slices.Concat(fl.untrustedStarts(ctx, p), plan.AddedTrusts(ctx, rt, p, fl.adds(ctx), fl.writeRefusal, fl.Roster.Trusts()), plan.Unaccepted(ctx, rt, p, fl.Agents), plan.UnapprovedMoves(ctx, rt, p, fl.approvesMoves()), fl.HomeDiffers(p))
}

// actingAs says, once, which caller each remote launcher has skein act as,
// when the plan starts anything: acting as a caller the launcher names is
// never hidden. A caller that could not be read is said as not read.
func (fl *crew) actingAs(ctx context.Context, p plan.Plan) []string {
	starts := false
	for _, act := range p.Actions {
		starts = starts || act.Starts()
	}
	if !starts {
		return nil
	}
	var out []string
	for _, a := range lifecycle.Actors(fl.Launcher) {
		line, err := a.ActsAs(ctx)
		if err != nil {
			line = "the caller skein acts as was not read: " + err.Error()
		}
		out = append(out, line)
	}
	return out
}

// writeRefusal is why --apply would refuse to write the runtime's file of
// the home labelled home, "" when it can or the runtime does not say.
func (fl *crew) writeRefusal(home string) string {
	if r, ok := fl.deps(nil).Runtime.(spec.TrustRefuser); ok {
		return r.WriteRefusal(home)
	}
	return ""
}

// approvesMoves is machine.toml's [accounts] approve_moves: off unless set.
func (fl *crew) approvesMoves() bool { return machineOf(fl.Tree.Machine).Accounts.ApprovesMoves() }
