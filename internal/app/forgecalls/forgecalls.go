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
	// In and Out are the shim's stdin and stdout, for a create that may be sent
	// again (tryCreate): any other call has the process's own.
	In  io.Reader
	Out io.Writer
	Now func() time.Time
	// Calls is where an agent's count is read from; nil is a count unread,
	// so only a watch is refused (R9).
	Calls Source
	// Rule is the share and cache a call goes by (RuleOf); nil is neither.
	Rule *Rule
	// Locker is the machine's lock, under which a create takes its turn; nil spaces
	// none, and says so.
	Locker spec.Locker
	// Wait waits as long as it is told, or until ctx ends; nil is the clock's.
	Wait func(ctx context.Context, long time.Duration) error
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
// where who is counted. A create waits for its turn among every fleet's
// (createTurn), and one with none in time is refused as they are; one the
// forge refuses for a limit is sent again in that time (tryCreate). A read
// the program can keep runs with [forge] cache.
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
	used, next := -1, time.Time{}
	if counted && !call.Watch && rule.Share > 0 {
		used, next = d.used(who, rule.Share)
	}
	by := d.now().Add(CreateWait)
	v := hourshare.Of(call, used, rule.Share, next)
	if v.Code == "" && call.Create {
		v = d.createTurn(ctx, by)
	}
	if v.Code != "" {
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
	if call.Once {
		return d.tryCreate(ctx, args, call.Stdin, by)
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
// read, which is said on Warn (R9), and, at or past share, when the next one
// goes through.
func (d Deps) used(who Caller, share int) (int, time.Time) {
	at, err := d.times(who.Project)
	if err != nil {
		d.warnf("skein: this agent's share of the forge is not checked: %v\n", err)
		return -1, time.Time{}
	}
	mine := at[who.Agent]
	return len(mine), nextAt(mine, share)
}

// Top is the agents of project that called the forge's program most in
// the last Window, at most n of them (0: every one), read through Calls:
// status's read, and the count below.
func (d Deps) Top(project string, n int) ([]Spend, error) {
	if d.Calls == nil {
		return nil, errNoEvents
	}
	return Spenders(d.Calls, project, d.now(), n)
}

// PastShare is, by agent of project, when the next call of each agent at or
// past share goes through; no entry for an agent under it, and none at all
// for a share of 0, which is no bound.
func (d Deps) PastShare(project string, share int) (map[string]time.Time, error) {
	if share <= 0 {
		return nil, nil
	}
	at, err := d.times(project)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for agent, mine := range at {
		if next := nextAt(mine, share); !next.IsZero() {
			out[agent] = next
		}
	}
	return out, nil
}

// nextAt is when an agent whose counted calls were made at, oldest first,
// is under share again, to the minute after, zero where it is under it now.
func nextAt(at []time.Time, share int) time.Time {
	if share <= 0 || len(at) < share {
		return time.Time{}
	}
	return at[len(at)-share].Add(Window).Truncate(time.Minute).Add(time.Minute)
}

// times is when each agent of project made its counted calls in the last
// Window, oldest first.
func (d Deps) times(project string) (map[string][]time.Time, error) {
	if d.Calls == nil {
		return nil, errNoEvents
	}
	calls, err := counted(d.Calls, project, d.now())
	at := map[string][]time.Time{}
	for _, e := range calls {
		at[e.Agent] = append(at[e.Agent], e.TS)
	}
	for _, mine := range at {
		slices.SortFunc(mine, time.Time.Compare)
	}
	return at, err
}

// now is Now's time, or the clock's.
func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// errNoEvents is a Deps with nothing to count the calls from.
var errNoEvents = errors.New("no events to count the calls from")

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
		Data: map[string]any{event.KeyForgeAPI: c.API, event.KeyForgeWrite: c.Write, event.KeyForgeCreate: c.Create}})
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
// of its own, how many of them wrote, and how many of those made something,
// which it limits apart from both.
type Spend struct {
	Project, Agent               string
	REST, GraphQL, Write, Create int
}

// Calls is every call s counts.
func (s Spend) Calls() int { return s.REST + s.GraphQL }

// Window is the stretch an agent's calls are counted over (hourshare's).
const Window = hourshare.Window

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

// counted is project's calls in the Window before now that count against an
// agent: the forge.call events src reads, less those with no agent or of an
// API skein does not meter. A day src could not read is an error beside what
// it did read.
func counted(src Source, project string, now time.Time) ([]spec.SpoolEvent, error) {
	since := now.Add(-Window)
	rd, err := src.OfKind(project, event.ForgeCall, since, now)
	if err == nil && len(rd.Unread) > 0 {
		err = errors.New(strings.Join(rd.Unread, "; "))
	}
	out := make([]spec.SpoolEvent, 0, len(rd.Events))
	for _, e := range rd.Events {
		api := e.Str(event.KeyForgeAPI)
		if e.Kind != event.ForgeCall || e.Src != event.SrcForge || e.Agent == "" || e.TS.Before(since) || e.TS.After(now) ||
			(api != spec.ForgeREST && api != spec.ForgeGraphQL) {
			continue
		}
		out = append(out, e)
	}
	return out, err
}

// Spenders are the agents of project that called the forge's program most
// in the Window before now, at most n of them (0: every one), most calls
// first, then by agent: the forge.call events src reads, counted. A call
// with no agent, or of an API skein does not meter, is not counted, as
// the index's table refused one. A day src could not read is an error
// beside what it did read, and so is an Engine that did not answer.
func Spenders(src Source, project string, now time.Time, n int) ([]Spend, error) {
	calls, err := counted(src, project, now)
	by := map[string]*Spend{}
	for _, e := range calls {
		api := e.Str(event.KeyForgeAPI)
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
		if c, ok := e.Data[event.KeyForgeCreate].(bool); ok && c {
			s.Create++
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

// Fleets is what the agents of projects together called in the Window before
// now, and why a project's calls were not all read, by project in its words.
func Fleets(src Source, projects []string, now time.Time) (Spend, []string) {
	var all Spend
	var unread []string
	for _, p := range projects {
		spent, err := Spenders(src, p, now, 0)
		if err != nil {
			unread = append(unread, p+": "+err.Error())
		}
		for _, s := range spent {
			all.REST, all.GraphQL, all.Write, all.Create = all.REST+s.REST, all.GraphQL+s.GraphQL, all.Write+s.Write, all.Create+s.Create
		}
	}
	return all, unread
}
