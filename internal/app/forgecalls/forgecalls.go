// Package forgecalls is an agent's calls of the forge's program, through
// skein's shim on its PATH (#3586): each is a line in the project's spool,
// which the index's feeder carries into its forge_calls table, so status can
// name the agents that spend the forge's shared quota. Before it runs, a call
// that watches is refused, and so is an agent's call past its share of the
// hour (hourshare), each a guard.decision line in the spool; a read the
// program can keep is asked to keep it for [forge] cache (Asks 2 to 4). The
// shim fails open (R9): a call skein cannot count, or whose share it cannot
// read, still runs, and says what was not counted or checked.
package forgecalls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/birdtable/skein/internal/domain/hourshare"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Caller is who runs the forge's program: the session's project and
// agent, as skein started it. A caller with neither is a person, whose
// calls are run and not counted.
type Caller struct{ Project, Agent string }

// Deps are what Run reaches: the forge's program, and where a call's line
// goes. A nil Append is the spool's own, under Dirs.
type Deps struct {
	Dirs   paths.Dirs
	CLI    spec.ForgeCLI
	Append func(ctx context.Context, d paths.Dirs, e spec.SpoolEvent) error
	// Events is given each line the spool's own Append writes, as well; nil
	// gives it none.
	Events spec.EngineEvents
	// Warn is where Run says what it could not count, the shim's stderr.
	Warn io.Writer
	Now  func() time.Time
	// Open opens the index an agent's count is read from; nil is a count
	// unread, so only a watch is refused (R9).
	Open func(paths.Dirs) (*index.Index, error)
	// Rule is the share and cache a call goes by (RuleOf); nil is neither.
	Rule *Rule
}

// A Rule is machine.toml's [forge] as a call goes by it: the agent's share
// of the hour, 0 for no bound, and how long a read is kept, 0 for no
// cache. Unread is why machine.toml could not be read, for Run to say.
type Rule struct {
	Share  int
	Cache  time.Duration
	Unread error
}

// A Machine is machine.toml as a Rule is read from it.
type Machine interface {
	ForgeShare() int
	ForgeCache() time.Duration
}

// RuleOf is m's rule, where err is why m could not be read: then no share,
// so the call runs unchecked (R9), and the cache m's zero value keeps.
func RuleOf(m Machine, err error) *Rule {
	if err != nil {
		return &Rule{Cache: m.ForgeCache(), Unread: err}
	}
	return &Rule{Share: m.ForgeShare(), Cache: m.ForgeCache()}
}

// The guard.decision line's keys and its one decision, as the hooks write
// theirs, so the morning report counts a refusal of the shim's with theirs.
const (
	keyGuard    = "guard"
	keyDecision = "decision"
	keyReason   = "reason"
	deny        = "deny"
)

// ErrNoCLI is a build that wired no forge program.
var ErrNoCLI = errors.New("this skein wired no forge program to run")

// Run counts who's call of the forge's program with args, a line in the
// project's spool, and then runs the real program, and is its exit status.
// A line that cannot be written is said on Warn and the call runs (R9).
//
// Before that, a call that watches is refused for every caller, the shim
// being on no PATH but a session's skein started, and an agent's call past
// its share is refused: each is 1, said on Warn, and a guard.decision line
// where who is counted. A read the program can keep runs with [forge] cache.
func Run(ctx context.Context, d Deps, who Caller, args []string) (int, error) {
	if d.CLI == nil {
		return 127, ErrNoCLI
	}
	rule := Rule{}
	if d.Rule != nil {
		rule = *d.Rule
	}
	call, counted := d.CLI.Of(args), who.Agent != "" && who.Project != ""
	if counted && rule.Unread != nil {
		d.warnf("skein: this agent's share of the forge is not checked: %v\n", rule.Unread)
	}
	used := -1
	if counted && !call.Watch && rule.Share > 0 {
		used = d.used(ctx, who)
	}
	if v := hourshare.Of(call, used, rule.Share); v.Code != "" {
		if counted {
			if err := d.decide(ctx, who, v); err != nil {
				d.warnf("skein: this refusal is not recorded: %v\n", err)
			}
		}
		d.warnf("skein: refused, this call of the forge: %s\n", v.Why)
		return 1, nil
	}
	if counted {
		if err := record(ctx, d, who, call); err != nil {
			d.warnf("skein: this call of the forge is not counted: %v\n", err)
		}
	}
	return d.CLI.Run(ctx, d.CLI.Cached(args, rule.Cache))
}

// warnf says format on Warn, where there is one.
func (d Deps) warnf(format string, a ...any) {
	if d.Warn == nil {
		return
	}
	_, _ = fmt.Fprintf(d.Warn, format, a...) //nolint:errcheck // a stderr that fails has no one to tell
}

// used is how many calls who made in the last Window, -1 where it cannot be
// read, which is said on Warn (R9).
func (d Deps) used(ctx context.Context, who Caller) int {
	n, err := d.count(ctx, who)
	if err != nil {
		d.warnf("skein: this agent's share of the forge is not checked: %v\n", err)
		return -1
	}
	return n
}

// Top is the agents of project that called the forge's program most in
// the last Window, at most n of them (0: every one), read through the
// index d.Open opens, which it closes again: status's read, and the count
// below.
func (d Deps) Top(ctx context.Context, project string, n int) ([]Spend, error) {
	if d.Open == nil {
		return nil, errors.New("no index to read the count from")
	}
	x, err := d.Open(d.Dirs)
	if err != nil {
		return nil, err
	}
	defer x.Close() //nolint:contextcheck // Close takes no context: it writes what the feeder holds, as every command's index does
	now := time.Now()
	if d.Now != nil {
		now = d.Now()
	}
	return Spenders(ctx, x, d.Dirs, project, now, n)
}

// count is how many calls who made in the last Window, from the index.
func (d Deps) count(ctx context.Context, who Caller) (int, error) {
	all, err := d.Top(ctx, who.Project, 0)
	for _, s := range all {
		if s.Agent == who.Agent {
			return s.Calls(), err
		}
	}
	return 0, err
}

// decide writes v, a refusal of who's call, as a guard.decision line in
// who's project's spool.
func (d Deps) decide(ctx context.Context, who Caller, v hourshare.Verdict) error {
	e := spec.SpoolEvent{Project: who.Project, Agent: who.Agent, Kind: spool.GuardDecision, Src: spool.SrcForge,
		Data: map[string]any{keyGuard: v.Code, keyDecision: deny, keyReason: v.Why}}
	return d.append(ctx, e)
}

// record writes c, who's call, as a line in who's project's spool.
func record(ctx context.Context, d Deps, who Caller, c spec.ForgeCall) error {
	return d.append(ctx, spec.SpoolEvent{Project: who.Project, Agent: who.Agent, Kind: spool.ForgeCall, Src: spool.SrcForge,
		Data: map[string]any{spool.KeyForgeAPI: c.API, spool.KeyForgeWrite: c.Write}})
}

// append writes e, stamped with Now, through Append or the spool's own.
func (d Deps) append(ctx context.Context, e spec.SpoolEvent) error {
	add := d.Append
	if add == nil {
		add = func(ctx context.Context, dirs paths.Dirs, e spec.SpoolEvent) error {
			return spool.AppendSent(ctx, d.Events, dirs, e)
		}
	}
	if d.Now != nil {
		e.TS = d.Now()
	}
	return add(ctx, d.Dirs, e)
}

// A Spend is one agent's calls of the forge's program over a stretch.
type Spend = index.ForgeSpend

// Window is the stretch status counts an agent's calls over: the forge's
// quotas are an hour's.
const Window = time.Hour

// spendRound bounds the round that writes what the spool fed, as a
// command's read of the hook events is bounded.
const spendRound = 2 * time.Second

// Spenders are the agents of project that called the forge's program most
// in the Window before now, at most n of them, read through x once the
// project's spool is fed to it.
func Spenders(ctx context.Context, x *index.Index, d paths.Dirs, project string, now time.Time, n int) ([]Spend, error) {
	dir, err := spool.Dir(d, project)
	if err != nil {
		return nil, err
	}
	since := now.Add(-Window)
	fd := x.Feeder()
	if err := spool.Feed(ctx, fd, dir, since); err != nil {
		return nil, err
	}
	if _, err := fd.Flush(ctx, index.Budget{Time: spendRound}); err != nil {
		return nil, err
	}
	return x.Read().ForgeSpenders(ctx, index.ForgeQuery{Project: project, Since: since, Limit: n})
}
