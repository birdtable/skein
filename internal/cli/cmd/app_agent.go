package cmd

// One agent as the app's screen of it reads it, through Skein Web's reader:
// what it waits on, the question skein kept for a person, the launcher that
// holds its session, and the last of what its session did.

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/view/read"
	"github.com/birdtable/skein/internal/watch"
)

// declaredKind is the kind of row the reader gives an agent of the roster.
const declaredKind = "declared"

// appLogLines is how many lines of an agent's session its log shows.
const appLogLines = 20

// appAgents reads the agents of the fleets s reads (tui.AgentSource).
type appAgents struct{ s *appSource }

// Agent is name in fleet as read now, or why it could not be read.
func (a appAgents) Agent(ctx context.Context, fleet, name string) tui.AgentRead {
	out := tui.AgentRead{Fleet: fleet, Name: name}
	rd, err := a.s.reader()
	if err != nil {
		out.Why = account.Pathless(err)
		return out
	}
	snap, err := rd.Snapshot(ctx, fleet, time.Time{})
	if err != nil {
		out.Why = account.Pathless(err)
		return out
	}
	at := slices.IndexFunc(snap.Agents, func(x api.Agent) bool { return x.Kind == declaredKind && x.Name == name })
	if at < 0 {
		out.Why = fleet + " declares no agent called " + name
		return out
	}
	readOf(&out, snap.Agents[at], snap)
	if out.Status != tui.StatusRunning {
		if holds, err := holdsOf(a.s.d, fleet).ReadStoppedIn(ctx); err == nil { // unread, its screen says off alone
			out.RoomFor = plan.RoomFor(holds[name])
		}
		return out
	}
	if up := statusread.LastStart(a.s.starts(fleet), name); !up.IsZero() {
		out.Up = &up
	}
	a.s.question(ctx, &out)
	in, h, by, err := a.s.wayIn(ctx, fleet, name)
	out.In = launcherName(by)
	if err != nil {
		out.NoWay = account.Pathless(err)
		return out
	}
	out.Back = in.Back(ctx, h)
	return out
}

// readOf puts what snap says of x in out.
func readOf(out *tui.AgentRead, x api.Agent, snap api.Snapshot) {
	out.Read, out.At, out.Kind, out.Status, out.Since = true, snap.At, x.Role, statuses[x.Standing()], x.Since
	out.Place = placeOf(x, snap.Agents)
	out.Wait, out.Holds = waitOf(x)
	if x.Account != nil {
		out.Account = *x.Account
	}
	if c := x.Context; c != nil && c.Used != nil && c.Limit > 0 {
		full := *c.Used * 100 / c.Limit
		out.Context = &full
	}
	for _, n := range snap.NeedsYou {
		if n.Agent != x.Name {
			continue
		}
		switch contract.Need(n.Kind) { //nolint:exhaustive // what holds it in a dialog is its state's to say
		case contract.NeedStalled:
			out.Stalled = needSays(n)
		case contract.NeedGuard, contract.NeedStandDown:
			out.Needs = needSays(n)
		}
	}
}

// needSays is n whole: its headline, then what it says of it.
func needSays(n api.NeedsYou) string {
	if n.Headline == "" || n.What == "" || n.Headline == n.What {
		return cmp.Or(n.Headline, n.What)
	}
	return n.Headline + ". " + n.What
}

// placeOf is who x leads, or whom it reports to where it leads none.
func placeOf(x api.Agent, agents []api.Agent) string {
	lead, all, below := map[string]string{}, 0, 0
	for _, a := range agents {
		if a.Kind == declaredKind {
			lead[a.Name] = a.Lead()
			all++
		}
	}
	for name := range lead {
		up := lead[name]
		for range lead { // as many steps up as there are agents, so a ring ends
			if up == x.Name && name != x.Name {
				below++
				break
			}
			up = lead[up]
		}
	}
	switch {
	case below > 0 && below == all-1:
		return "leads every team"
	case below > 0:
		return "leads " + plural(below, "agent", "agents")
	case x.Lead() == "":
		return "reports to you"
	}
	return "reports to " + x.Lead()
}

// waitOf is what reaches x: a note at its prompt, or its session's keys alone
// where the runtime says it waits on a person, and then what it is held at.
func waitOf(x api.Agent) (tui.Wait, string) {
	switch contract.State(x.State) { //nolint:exhaustive // any other state runs nothing or was not read, which its status says
	case contract.Idle:
		return tui.WaitPrompt, ""
	case contract.Working, contract.Starting, contract.StandingDown:
		return tui.WaitNone, ""
	case contract.WaitingOnYou:
		seen := contract.Seen{State: contract.WaitingOnYou}
		if len(x.Annotate) > 0 {
			seen.WaitingFor = x.Annotate[0]
		}
		held := map[contract.Need]string{contract.NeedPermission: "a permission prompt", contract.NeedLogin: "a trust or login step", contract.NeedQuestion: "a question"}
		need, _ := contract.NeedFor(seen)
		return tui.WaitDialog, cmp.Or(held[need], "a dialog")
	}
	return tui.WaitUnread, ""
}

// question puts in out the newest question its agent asked that skein kept
// and nobody answered, or why that was not read.
func (s *appSource) question(ctx context.Context, out *tui.AgentRead) {
	from := engineNotices(s.d.State)
	if from == nil {
		out.QuestionWhy = errNoEngineHere.Error()
		return
	}
	rows, err := from.OpenNotices(ctx, out.Fleet)
	if err != nil {
		out.QuestionWhy = account.Pathless(err)
		return
	}
	asked := slices.DeleteFunc(watch.AskedOf(rows), func(q watch.Asked) bool { return q.Agent != out.Name })
	if len(asked) == 0 {
		return
	}
	lines, _, err := ledger.ReadPick(s.d, out.Fleet, spec.LedgerPick{Actions: []string{spec.LedgerDecision}})
	if err != nil {
		out.QuestionWhy = account.Pathless(err)
		return
	}
	answered := map[string]bool{}
	for _, l := range lines {
		if key, ok := strings.CutPrefix(l.Reason, spec.DecisionAnswered+" "); ok {
			answered[key] = true
		}
	}
	for _, q := range asked {
		if !answered[q.Key] {
			out.Question, out.Ask, out.Asked = q.Text, q.Key, &q.At
			return
		}
	}
}

// errNoWay is a launcher that takes nobody into the session it holds.
var errNoWay = errors.New("its launcher only names the command that opens it")

// wayIn is the launcher that takes a person into name's session, that session
// and the launcher's name, or why none does.
func (s *appSource) wayIn(ctx context.Context, fleet, name string) (spec.Attacher, spec.Handle, string, error) {
	tree, err := s.treeOf(fleet) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		return nil, spec.Handle{}, "", err
	}
	on := tree.Formation.Launcher
	if e, err := tree.Resolve(name); err == nil {
		on = e.LauncherOr(on)
	}
	l, h := statusRead{dirs: s.d}.heldHandle(ctx, tree, name, on)
	if l == nil || h == nil {
		return nil, spec.Handle{}, on, errors.New(launcherName(on) + " holds no session of it that skein made")
	}
	in := takesIn(l, h, h.Launcher)
	if in == nil {
		return nil, spec.Handle{}, on, errNoWay
	}
	return in, *h, h.Launcher, nil
}

// treeOf is fleet's roster with its files, as a start reads them.
func (s *appSource) treeOf(fleet string) (*config.Tree, error) {
	projects, err := s.projects()
	if err != nil {
		return nil, err
	}
	mp, err := machine.ConfigPath(s.d)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		if p.Name == fleet {
			return config.LoadKept(config.Paths{Roster: p.File, Machine: mp, Dirs: s.d})
		}
	}
	return nil, errors.New("skein knows no fleet called " + fleet)
}

// launcherName is a launcher as a person writes it.
func launcherName(name string) string {
	if said, ok := map[string]string{"superset": "Superset", "orca": "Orca"}[name]; ok {
		return said
	}
	return name
}

// Log is the last of what name's session did, a line a tool call, oldest
// first, each as Skein Web shows it, redacted.
func (a appAgents) Log(ctx context.Context, fleet, name string) tui.AgentLog {
	rd, err := a.s.reader()
	if err != nil {
		return tui.AgentLog{Why: account.Pathless(err)}
	}
	d, err := rd.Agent(ctx, fleet, name, read.Window{})
	if err != nil {
		return tui.AgentLog{Why: account.Pathless(err)}
	}
	return tui.AgentLog{Read: true, Lines: logOf(d.Steps)}
}

// logOf is the newest appLogLines of steps, which come newest first, as lines
// with the newest last.
func logOf(steps []api.Step) []string {
	steps = slices.Clone(steps[:min(len(steps), appLogLines)])
	slices.Reverse(steps)
	out := make([]string, len(steps))
	for i, s := range steps {
		line := s.At.Local().Format("15:04") + "  " + s.Tool
		if t := strings.Join(strings.Fields(s.Target), " "); t != "" {
			line += "  " + t
		}
		switch {
		case s.OK != nil && !*s.OK:
			line += "  failed"
		case s.OK == nil:
			line += "  no result yet"
		case s.Millis != nil && *s.Millis >= 1000:
			line += "  " + strconv.FormatInt(*s.Millis/1000, 10) + "s"
		}
		out[i] = line
	}
	return out
}
