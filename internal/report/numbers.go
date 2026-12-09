package report

// The night in numbers: what the span's events, which skein-engine keeps,
// count for each roster agent and for the fleet. This file counts restarts,
// limits hit, failed turns and runtime; numbers_more.go the tokens by kind,
// the databases' sizes and the runtime's version.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// RateLimit is the error a turn that failed at the account's usage limit
// carries in its turn.error event: the runtime's StopFailure kind.
const RateLimit = "rate_limit"

// Numbers is the night in numbers: a row an agent, in roster order, and
// the fleet's sums.
type Numbers struct {
	Agents []AgentNumbers `json:"agents"`
	Fleet  Counts         `json:"fleet"`
	// Sizes are the machine's databases' sizes at the night's start and
	// end, nil when they were not read.
	Sizes []SizeAt `json:"sizes"`
	// Runtime is the runtime's version, as its adapter reports it, nil
	// when it could not be read.
	Runtime *string `json:"runtime"`
}

// AgentNumbers is one agent's counts, and the counts that reached the
// roster's [report] flags.
type AgentNumbers struct {
	Agent string `json:"agent"`
	Counts
	Flagged []string `json:"flagged"`
}

// Counts are what the span's events count. A count the events could not
// say is nil, never 0 (R5).
type Counts struct {
	// Restarts are the starts after the first in the span, as the
	// restarts section lists them: a compact or a clear is not one.
	Restarts *int `json:"restarts"`
	// LimitsHit are the turns that failed at the usage limit.
	LimitsHit *int `json:"limitsHit"`
	// FailedTurns are the turns that failed for any other reason.
	FailedTurns *int `json:"failedTurns"`
	// RuntimeMinutes are the minutes its sessions ran inside the span.
	RuntimeMinutes *int `json:"runtimeMinutes"`
	// Kinds are its tokens by the kind of action that spent them, from the
	// Engine's rows: nil when they were not read.
	Kinds []KindTokens `json:"kinds"`
}

// numbers counts the night from in's events and the restarts r found.
func (r *Report) numbers(in Inputs) {
	r.Numbers = Numbers{Agents: []AgentNumbers{}}
	read := in.EventsErr == "" && len(in.Events.Unread) == 0 && in.Events.Torn == 0
	restarts, limits, failed := map[string]int{}, map[string]int{}, map[string]int{}
	for _, rs := range r.Restarts {
		restarts[rs.Agent]++
	}
	for _, e := range in.Events.Events {
		if e.Kind != spec.SpoolTurnError || e.Agent == "" {
			continue
		}
		if e.Str("error") == RateLimit {
			limits[e.Agent]++
		} else {
			failed[e.Agent]++
		}
	}
	restartsFlag, failedFlag := 0, 0
	if in.Flags != nil {
		restartsFlag, failedFlag = in.Flags()
	}
	fleet := Counts{}
	if read {
		fleet = Counts{Restarts: new(0), LimitsHit: new(0), FailedTurns: new(0), RuntimeMinutes: new(0)}
	}
	if in.SpansErr == "" && in.Spans != nil {
		fleet.Kinds = []KindTokens{}
	}
	for _, a := range in.Agents {
		n := AgentNumbers{Agent: a.Name, Flagged: []string{}}
		n.Kinds = kindsOf(in, a.Name)
		if read {
			n.Restarts, n.LimitsHit, n.FailedTurns = new(restarts[a.Name]), new(limits[a.Name]), new(failed[a.Name])
			n.RuntimeMinutes = runtime(in, a)
			n.Flagged = flags(n.Counts, restartsFlag, failedFlag)
		}
		fleet = fleet.plus(n.Counts)
		r.Numbers.Agents = append(r.Numbers.Agents, n)
	}
	r.Numbers.Fleet = fleet
	r.Numbers.Sizes = sizesAt(in)
	if in.RuntimeErr == "" && in.Runtime != "" {
		r.Numbers.Runtime = new(in.Runtime)
	}
}

// flags are the counts of c that reached their flag, 0 being no flag.
func flags(c Counts, restarts, failedTurns int) []string {
	out := []string{}
	if restarts > 0 && c.Restarts != nil && *c.Restarts >= restarts {
		out = append(out, fmt.Sprintf("%d restarts, the flag is %d", *c.Restarts, restarts))
	}
	if failedTurns > 0 && c.FailedTurns != nil && *c.FailedTurns >= failedTurns {
		out = append(out, fmt.Sprintf("%d failed turns, the flag is %d", *c.FailedTurns, failedTurns))
	}
	return out
}

// plus is c with o's counts added: a count unread in either is unread.
func (c Counts) plus(o Counts) Counts {
	add := func(a, b *int) *int {
		if a == nil || b == nil {
			return nil
		}
		return new(*a + *b)
	}
	return Counts{Restarts: add(c.Restarts, o.Restarts), LimitsHit: add(c.LimitsHit, o.LimitsHit),
		FailedTurns: add(c.FailedTurns, o.FailedTurns), RuntimeMinutes: add(c.RuntimeMinutes, o.RuntimeMinutes),
		Kinds: plusKinds(c.Kinds, o.Kinds)}
}

// runtime is the minutes a's sessions ran inside the span, nil when one of
// them has no end the events say and is not a's running session. A session
// with no start in the span ran from the span's start; one with no end runs
// still when it is the session of a's latest event and a is running. An
// agent running with no session in the span's events ran all of it, since a
// start would have been one.
func runtime(in Inputs, a Agent) *int {
	sessions, latest := sessionsOf(in, a.Name)
	running := a.State.Running()
	if len(sessions) == 0 {
		if running {
			return new(minutesIn(in.Since, in.Now, in))
		}
		return new(0)
	}
	total := 0
	for id, s := range sessions {
		to := s.to
		if !s.end {
			if id != latest || !running {
				return nil
			}
			to = in.Now
		}
		total += minutesIn(s.from, to, in)
	}
	return &total
}

// A session is one session's span as the events say it: from its first
// start, or the report's, to its end, when they hold one.
type session struct {
	from, to   time.Time
	begun, end bool
}

// sessionsOf are agent's sessions in in's events, by id, and the id of the
// one its latest event belongs to.
func sessionsOf(in Inputs, agent string) (map[string]*session, string) {
	sessions := map[string]*session{}
	var latest string
	var latestAt time.Time
	for _, e := range in.Events.Events {
		if e.Agent != agent || e.Session == "" {
			continue
		}
		s, ok := sessions[e.Session]
		if !ok {
			s = &session{from: in.Since}
			sessions[e.Session] = s
		}
		switch {
		case e.Kind == spec.SpoolSessionStart && !s.begun:
			s.from, s.begun = e.TS, true
		case e.Kind == spec.SpoolSessionEnd:
			s.to, s.end = e.TS, true
		}
		if latest == "" || !e.TS.Before(latestAt) {
			latest, latestAt = e.Session, e.TS
		}
	}
	return sessions, latest
}

// minutesIn is the whole minutes of from..to that fall inside the span.
func minutesIn(from, to time.Time, in Inputs) int {
	if from.Before(in.Since) {
		from = in.Since
	}
	if to.After(in.Now) {
		to = in.Now
	}
	if !to.After(from) {
		return 0
	}
	return int(to.Sub(from) / time.Minute)
}

func numberSection(b *strings.Builder, n Numbers) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## The night in numbers\n\n| agent | restarts | limits hit | failed turns | runtime |\n|---|---|---|---|---|\n")
	row := func(name string, c Counts) {
		p("| %s | %s | %s | %s | %s |\n", name, count(c.Restarts), count(c.LimitsHit), count(c.FailedTurns), runtimeWords(c.RuntimeMinutes))
	}
	for _, a := range n.Agents {
		row(a.Agent, a.Counts)
	}
	row("fleet", n.Fleet)
	for _, a := range n.Agents {
		for _, f := range a.Flagged {
			p("- %s: %s\n", a.Agent, f)
		}
	}
	moreLines(b, n)
}

// unreadWord stands in a table's cell for a count not read.
const unreadWord = "unread"

// count is n in words, unreadWord for nil.
func count(n *int) string {
	if n == nil {
		return unreadWord
	}
	return strconv.Itoa(*n)
}

// runtimeWords is minutes as hours and minutes, unreadWord for nil.
func runtimeWords(n *int) string {
	if n == nil {
		return unreadWord
	}
	return minutes(time.Duration(*n) * time.Minute)
}
