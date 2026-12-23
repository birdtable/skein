// Package forgecalls is an agent's calls of the forge's program, through
// skein's shim on its PATH: each is a forge.call event of the
// project's, and an hour of them, read through a Source and counted here,
// lets status name the agents that spend the forge's shared quota. Before it runs, a call
// that watches is refused, and so is an agent's call past its share of the
// hour (hourshare), each a guard.decision line in the spool; a read the
// program can keep is asked to keep it for [forge] cache (Asks 2 to 4). The
// shim fails open (R9): a call skein cannot count, or whose share it cannot
// read, still runs, and says what was not counted or checked.
package forgecalls

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/hourshare"
	"github.com/birdtable/skein/internal/facts/event"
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
	// Calls is where an agent's count is read from; nil is a count unread,
	// so only a watch is refused (R9).
	Calls Source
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
// A call that asks the forge nothing runs as it is: neither counted nor
// refused.
func Run(ctx context.Context, d Deps, who Caller, args []string) (int, error) {
	if d.CLI == nil {
		return 127, ErrNoCLI
	}
	call := d.CLI.Of(args)
	if call.Local {
		return d.CLI.Run(ctx, args)
	}
	rule := Rule{}
	if d.Rule != nil {
		rule = *d.Rule
	}
	counted := who.Agent != "" && who.Project != ""
	if counted && rule.Unread != nil {
		d.warnf("skein: this agent's share of the forge is not checked: %v\n", rule.Unread)
	}
	used := -1
	if counted && !call.Watch && rule.Share > 0 {
		used = d.used(who)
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
func (d Deps) used(who Caller) int {
	n, err := d.count(who)
	if err != nil {
		d.warnf("skein: this agent's share of the forge is not checked: %v\n", err)
		return -1
	}
	return n
}

// Top is the agents of project that called the forge's program most in
// the last Window, at most n of them (0: every one), read through Calls:
// status's read, and the count below.
func (d Deps) Top(project string, n int) ([]Spend, error) {
	if d.Calls == nil {
		return nil, errors.New("no events to count the calls from")
	}
	now := time.Now()
	if d.Now != nil {
		now = d.Now()
	}
	return Spenders(d.Calls, project, now, n)
}

// count is how many calls who made in the last Window.
func (d Deps) count(who Caller) (int, error) {
	all, err := d.Top(who.Project, 0)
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
	e := spec.SpoolEvent{Project: who.Project, Agent: who.Agent, Kind: event.GuardDecision, Src: event.SrcForge,
		Data: map[string]any{keyGuard: v.Code, keyDecision: deny, keyReason: v.Why}}
	return d.append(ctx, e)
}

// record writes c, who's call, as a line in who's project's spool.
func record(ctx context.Context, d Deps, who Caller, c spec.ForgeCall) error {
	return d.append(ctx, spec.SpoolEvent{Project: who.Project, Agent: who.Agent, Kind: event.ForgeCall, Src: event.SrcForge,
		Data: map[string]any{event.KeyForgeAPI: c.API, event.KeyForgeWrite: c.Write}})
}

// append writes e, stamped with Now, through Append or the spool's own.
func (d Deps) append(ctx context.Context, e spec.SpoolEvent) error {
	add := d.Append
	if add == nil {
		add = func(ctx context.Context, dirs paths.Dirs, e spec.SpoolEvent) error {
			return event.Send(ctx, d.Events, dirs, e)
		}
	}
	if d.Now != nil {
		e.TS = d.Now()
	}
	return add(ctx, d.Dirs, e)
}

// A Spend is one agent's calls of the forge's program over a stretch: its
// REST and its GraphQL ones, which the forge meters each against a quota
// of its own, and how many of them wrote.
type Spend struct {
	Project, Agent       string
	REST, GraphQL, Write int
}

// Calls is every call s counts.
func (s Spend) Calls() int { return s.REST + s.GraphQL }

// Window is the stretch status counts an agent's calls over: the forge's
// quotas are an hour's.
const Window = time.Hour

// Wired is where the calls under d are counted from: the build's wired
// events, skein-engine's rows, asked by kind where they can be. Where none
// are wired, every read says so.
func Wired(d paths.Dirs) Source {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return unwired{err}
	}
	if k, ok := src.(Source); ok {
		return k
	}
	return byKind{src}
}

// byKind is an event source read as a Source, by kind where it can be.
type byKind struct{ src spec.EventSource }

// OfKind is the source's events of project from from to to.
func (s byKind) OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error) {
	return spec.ReadKind(s.src, project, kind, from, to)
}

// unwired is a Source where no events are wired: each read is its error.
type unwired struct{ err error }

// OfKind is no events, and the error that none are wired.
func (s unwired) OfKind(string, string, time.Time, time.Time) (spec.SpoolRead, error) {
	return spec.SpoolRead{}, s.err
}

// A Source reads a project's events over a span, those of kind with the
// rest: statusread.Events is one, skein-engine's rows.
type Source interface {
	OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error)
}

// Spenders are the agents of project that called the forge's program most
// in the Window before now, at most n of them (0: every one), most calls
// first, then by agent: the forge.call events src reads, counted. A call
// with no agent, or of an API skein does not meter, is not counted, as
// the index's table refused one. A day src could not read is an error
// beside what it did read, and so is an Engine that did not answer.
func Spenders(src Source, project string, now time.Time, n int) ([]Spend, error) {
	since := now.Add(-Window)
	rd, err := src.OfKind(project, event.ForgeCall, since, now)
	if err == nil && len(rd.Unread) > 0 {
		err = errors.New(strings.Join(rd.Unread, "; "))
	}
	by := map[string]*Spend{}
	for _, e := range rd.Events {
		api := e.Str(event.KeyForgeAPI)
		if e.Kind != event.ForgeCall || e.Src != event.SrcForge || e.Agent == "" || e.TS.Before(since) || e.TS.After(now) ||
			(api != spec.ForgeREST && api != spec.ForgeGraphQL) {
			continue
		}
		s := by[e.Agent]
		if s == nil {
			s = &Spend{Project: project, Agent: e.Agent}
			by[e.Agent] = s
		}
		if api == spec.ForgeREST {
			s.REST++
		} else {
			s.GraphQL++
		}
		if w, ok := e.Data[event.KeyForgeWrite].(bool); ok && w {
			s.Write++
		}
	}
	out := make([]Spend, 0, len(by))
	for _, s := range by {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b Spend) int {
		return cmp.Or(cmp.Compare(b.Calls(), a.Calls()), cmp.Compare(a.Agent, b.Agent))
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out, err
}
