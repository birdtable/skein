// Package report is the morning report: a night read back from what the
// machine kept. It leads with what needs the operator, then what E2E proved overnight, then failures, stalls, guard
// refusals, restarts with their config hashes, tokens and RAM per role, and
// queue waits. It is pure: Build takes what was read, and says what was
// not.
package report

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// Schema is the --json form's.
const Schema = 1

// Minutes are the review estimates per item, a person's minutes, and the
// reason each is that: a permission is a yes or no, a question needs
// reading, a stall needs a look at the session, a failed proof needs its
// log read and a ticket.
var Minutes = map[string]int{
	watch.WaitingPermission: 2,
	watch.WaitingTrust:      2,
	watch.WaitingInput:      4,
	watch.Waiting:           4,
	watch.Stalled:           5,
	watch.Silent:            5,
	watch.HookSilent:        5,
	watch.Deaf:              5,
	watch.TurnFailed:        5,
	"failed E2E":            10,
	"stopped unexpectedly":  5,
	"waiting for E2E":       1,
	"config changed":        1,
	NoticesNeed:             2,
	watch.SlotStalled:       5,

	string(contract.NeedGuard):  2,
	string(contract.NeedEngine): 1,
}

// An Agent is one roster agent as status read it at the report's end.
type Agent struct {
	Name, Kind, Parent string
	State              contract.State
	Note               string
	// ConfigFields are the fields changed since its start, nil for none
	// or unread.
	ConfigFields []string
	// HeldBy is the guard that holds a queued agent's start, "" for none
	// or unread, and Why the hold as status says it.
	HeldBy, Why string
}

// A Restart is one start of an agent after another in the span, with the
// config hash before and after.
type Restart struct {
	Agent  string    `json:"agent"`
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Fields []string  `json:"fields,omitempty"`
}

// Inputs are what Build reads.
type Inputs struct {
	Project    string
	Since, Now time.Time
	Agents     []Agent
	Events     spec.SpoolRead
	EventsErr  string
	// Logs are the run logs read, by path; LogsErr why some were not, a
	// line a place.
	Logs     map[string]string
	LogsErr  []string
	Findings []watch.Finding
	// Fields is the config diff between two hashes for an agent, nil
	// when either is not stored.
	Fields func(agent, from, to string) []string
	// Disk is the free space and what scratch and tmp take, a line each.
	Disk []string
	// Budgets are the agents and open items at warn_at of a budget or past
	// it, a line each: warned, never stopped.
	Budgets []string
	// Spans are what the Engine's rows say each agent did over the span,
	// by agent: every session's, not only the one it is bound to now. An
	// agent with no rows is absent and did nothing; SpansErr is why the
	// rows were not read, when none of it was.
	Spans    map[string]spec.ReportAgent
	SpansErr string
	// Sizes are the machine's databases' sizes over the span's days, the
	// Engine's database_sizes; SizesErr is why they were not read.
	Sizes    []spec.DatabaseSize
	SizesErr string
	// Runtime is the runtime's version as its adapter reports it;
	// RuntimeErr is why it could not be read.
	Runtime    string
	RuntimeErr string
	// Questions are those routed up the chain: decided and still open.
	Questions Questions
	// Flags are the roster's [report] flags: an agent's restarts or failed
	// turns at or over one are flagged in the night in numbers, and 0, or
	// no Flags, flags nothing.
	Flags func() (restarts, failedTurns int)
	// Held are each agent's notes waiting undelivered at Now, and Unsent
	// the latest event of each agent's not yet taken in, UnsentErr why they
	// were not read. NoteHeldAfter is how long either may wait before the
	// night counts it open, 0 for formation.DefaultNoteHeldAfter.
	Held          []Held
	Unsent        map[string]time.Time
	UnsentErr     string
	NoteHeldAfter time.Duration
	// PastLimit are the starts a person lifted the account's limit for in
	// the span, by agent, read from the ledger: LedgerRead says it was read
	// and LedgerErr why it was not.
	PastLimit  map[string]int
	LedgerRead bool
	LedgerErr  string
	// EngineDown is the Engine not up as the report was read.
	EngineDown bool
}

// A Need is one item for the operator.
type Need struct {
	Agent   string `json:"agent,omitempty"`
	What    string `json:"what"`
	Kind    string `json:"kind"`
	Minutes int    `json:"minutes"`
}

// An Item is one line of a section: when, who, what.
type Item struct {
	At    time.Time `json:"at,omitzero"`
	Agent string    `json:"agent"`
	What  string    `json:"what"`
}

// NotBlockedPhrase is what a lead's reply says when the agent it was told was stalled is not
// blocked.
const NotBlockedPhrase = "not blocked"

// StallNotices are the stall notices one lead was told over the span, and what the lead did
// with them: Answered is a reply of the lead's to the stalled agent after the notice,
// NotBlocked those saying so, and Unread the replies whose text the spool did not keep, which
// are never counted as "not blocked", since an unread reply is not a no.
type StallNotices struct {
	Lead       string `json:"lead"`
	Notices    int    `json:"notices"`
	Answered   int    `json:"answered"`
	NotBlocked int    `json:"notBlocked"`
	Unread     int    `json:"unread"`
}

// A Refusal is one guard's denies of one agent.
type Refusal struct {
	Guard  string    `json:"guard"`
	Agent  string    `json:"agent"`
	Count  int       `json:"count"`
	Last   time.Time `json:"last"`
	Reason string    `json:"reason"`
}

// Tokens are a role's four counts.
type Tokens struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cacheRead"`
	CacheWrite int64 `json:"cacheWrite"`
}

// A Role is one role's use over the span.
type Role struct {
	Role   string   `json:"role"`
	Agents []string `json:"agents"`
	Tokens Tokens   `json:"tokens"`
	// TokensUnread are the agents whose tokens were not read, and
	// CallsUnread the calls of its agents one of whose counts was not:
	// each adds nothing, unread, never 0.
	TokensUnread []string `json:"tokensUnread,omitempty"`
	CallsUnread  int64    `json:"callsUnread,omitempty"`
	// RAMPeak is the sum of each agent's largest sampled footprint, nil
	// when no sample was kept.
	RAMPeak *int64 `json:"ramPeak"`
}

// A Wait is one start held in the queue.
type Wait struct {
	Agent    string     `json:"agent"`
	Held     time.Time  `json:"held"`
	Admitted *time.Time `json:"admitted"`
	Why      string     `json:"why,omitempty"`
}

// E2E is the proof of record: each subject's last verdict.
type E2E struct {
	Proven  []spec.Verdict `json:"proven"`
	Waiting []spec.Verdict `json:"waiting"`
	Failed  []spec.Verdict `json:"failed"`
}

// Report is the morning report.
type Report struct {
	Schema        int            `json:"schema"`
	Project       string         `json:"project"`
	Since         time.Time      `json:"since"`
	Until         time.Time      `json:"until"`
	Decided       []Item         `json:"decided"`
	Open          []Item         `json:"open"`
	NeedsYou      []Need         `json:"needsYou"`
	ReviewMinutes int            `json:"reviewMinutes"`
	E2E           E2E            `json:"e2e"`
	Failures      []Item         `json:"failures"`
	Stalls        []Item         `json:"stalls"`
	StallNotices  []StallNotices `json:"stallNotices"`
	Told          []Told         `json:"told"`
	Refusals      []Refusal      `json:"refusals"`
	Blocked       []Blocked      `json:"blocked"`
	Restarts      []Restart      `json:"restarts"`
	Numbers       Numbers        `json:"numbers"`
	Roles         []Role         `json:"roles"`
	QueueWaits    []Wait         `json:"queueWaits"`
	Spans         []Span         `json:"spans"`
	Wakes         *Wakes         `json:"wakes"`
	Dialogs       Dialogs        `json:"dialogs"`
	Notes         Notes          `json:"notes"`
	// PastLimitStarts are the starts --past-limit let past a full account in
	// the span: nil when the ledger was not read, never 0.
	PastLimitStarts *int     `json:"pastLimitStarts"`
	Unread          []string `json:"unread"`
	Disk            []string `json:"-"`
	Budgets         []string `json:"budgets,omitempty"`
}

// Build is the report over in.
func Build(in Inputs) Report {
	r := Report{Schema: Schema, Project: in.Project, Since: in.Since, Until: in.Now, Decided: []Item{}, Open: []Item{}, NeedsYou: []Need{}, Failures: []Item{}, Stalls: []Item{}, StallNotices: []StallNotices{}, Told: []Told{},
		Refusals: []Refusal{}, Blocked: []Blocked{}, Restarts: []Restart{}, Roles: []Role{}, QueueWaits: []Wait{}, Spans: []Span{}, Unread: []string{},
		E2E: E2E{Proven: []spec.Verdict{}, Waiting: []spec.Verdict{}, Failed: []spec.Verdict{}}}
	if in.EventsErr != "" {
		r.Unread = append(r.Unread, "skein-engine's events: "+in.EventsErr)
	}
	r.Unread = append(r.Unread, in.Events.Unread...)
	r.Decided, r.Open = append(r.Decided, in.Questions.Decided...), append(r.Open, in.Questions.Open...)
	r.Unread = append(r.Unread, in.Questions.Unread...)
	if in.Events.Torn > 0 {
		r.Unread = append(r.Unread, english.Plural(in.Events.Torn, "event", "")+" torn, skipped")
	}
	r.e2e(in)
	r.failures(in)
	r.stalls(in)
	r.refusals(in)
	r.blocked(in)
	r.restarts(in)
	r.numbers(in)
	r.roles(in)
	r.queue(in)
	r.told(in)
	r.spans(in)
	r.judged(in)
	r.needs(in)
	r.inZone(in.Now.Location())
	r.Disk, r.Budgets = in.Disk, in.Budgets
	return r
}

// inZone puts every time in the report in loc, the zone it was made in, so
// the --json form and the Markdown read one zone: the spool keeps UTC, and
// --since is a person's local time (N-06).
func (r *Report) inZone(loc *time.Location) {
	in := func(t *time.Time) {
		if !t.IsZero() {
			*t = t.In(loc)
		}
	}
	in(&r.Since)
	in(&r.Until)
	for _, l := range [][]Item{r.Failures, r.Stalls, r.Decided, r.Open} {
		for i := range l {
			in(&l[i].At)
		}
	}
	for i := range r.Refusals {
		in(&r.Refusals[i].Last)
	}
	for i := range r.Restarts {
		in(&r.Restarts[i].At)
	}
	for i := range r.Notes.Held {
		in(&r.Notes.Held[i].Since)
	}
	for i := range r.Notes.Unsent {
		in(&r.Notes.Unsent[i].Latest)
	}
	for i := range r.QueueWaits {
		in(&r.QueueWaits[i].Held)
		if a := r.QueueWaits[i].Admitted; a != nil {
			t := a.In(loc)
			r.QueueWaits[i].Admitted = &t
		}
	}
	for _, l := range [][]spec.Verdict{r.E2E.Proven, r.E2E.Waiting, r.E2E.Failed} {
		for i := range l {
			in(&l[i].At)
		}
	}
}

func (r *Report) needs(in Inputs) {
	add := func(agent, kind, what string) {
		r.NeedsYou = append(r.NeedsYou, Need{Agent: agent, Kind: kind, What: what, Minutes: Minutes[kind]})
	}
	// Only what a person can do now (contract.NeedFor), the view's rule: a
	// silence, a crash, a failed or waiting E2E and an old config each have
	// their own section.
	if in.EngineDown {
		add("", string(contract.NeedEngine), "the Engine is down, so every tool call is refused: "+reasons.StartEngine())
	}
	waits := map[string]bool{}
	for _, a := range in.Agents {
		need, ok := contract.NeedFor(contract.Seen{State: a.State, WaitingFor: a.Note, HeldBy: a.HeldBy})
		switch {
		case !ok:
		case need == contract.NeedGuard:
			add(a.Name, string(need), a.Name+" "+a.Why)
		default:
			waits[a.Name] = true
		}
	}
	// The trust dialog is NeedFor's trust step, which no record may show.
	for _, f := range in.Findings {
		wait := waits[f.Agent] && f.Kind != watch.SlotStalled
		if wait || f.Kind == watch.WaitingTrust || f.Kind == watch.SlotStalled {
			add(f.Agent, f.Kind, f.Line(in.Now))
		}
	}
	for _, n := range r.NeedsYou {
		r.ReviewMinutes += n.Minutes
	}
}

var datedLog = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})`)

// e2e reads the verdicts: the run logs, oldest file first, then the
// verdicts are the verdicts in text, from where, and the lines of it that
// open as a verdict and do not read as one are said among what the report
// did not read: a rejected verdict line is never silent.
func (r *Report) verdicts(read spec.VerdictReader, text, where string) []spec.Verdict {
	vs, rejected := read(text, where)
	if rejected != "" {
		r.Unread = append(r.Unread, rejected)
	}
	return vs
}

// latest is each subject's last verdict, in the order first seen: a later verdict on a
// subject replaces an earlier one.
func latest(vs []spec.Verdict) []spec.Verdict {
	idx := map[string]int{}
	var out []spec.Verdict
	for _, v := range vs {
		if i, ok := idx[v.Subject]; ok {
			out[i] = v
			continue
		}
		idx[v.Subject] = len(out)
		out = append(out, v)
	}
	return out
}

// messages of the span by time; a later verdict replaces an earlier.
func (r *Report) e2e(in Inputs) {
	for _, e := range in.LogsErr {
		r.Unread = append(r.Unread, "the run logs: "+e)
	}
	read, err := spec.WiredVerdicts()
	if err != nil {
		r.Unread = append(r.Unread, "the E2E verdicts: "+err.Error())
		return
	}
	files := make([]string, 0, len(in.Logs))
	for f := range in.Logs {
		if m := datedLog.FindString(f); m != "" && m < in.Since.UTC().AddDate(0, 0, -1).Format("2006-01-02") {
			continue // a log from before the night
		}
		files = append(files, f)
	}
	slices.SortFunc(files, func(a, b string) int {
		return cmp.Or(strings.Compare(datedLog.FindString(a), datedLog.FindString(b)), strings.Compare(a, b))
	})
	var all []spec.Verdict
	for _, f := range files {
		all = append(all, r.verdicts(read, in.Logs[f], f)...)
	}
	msgs := r.sentVerdicts(read, in)
	slices.SortStableFunc(msgs, func(a, b spec.Verdict) int { return a.At.Compare(b.At) })
	for _, v := range latest(append(all, msgs...)) {
		switch v.Verdict {
		case spec.VerdictProven:
			r.E2E.Proven = append(r.E2E.Proven, v)
		case spec.VerdictFailed:
			r.E2E.Failed = append(r.E2E.Failed, v)
		default:
			r.E2E.Waiting = append(r.E2E.Waiting, v)
		}
	}
}

func (r *Report) failures(in Inputs) {
	// A failed proof is a failure with its minutes; a waiting one is
	// counted, with its minutes, in the E2E section.
	for _, v := range r.E2E.Failed {
		what := "failed E2E " + v.Subject
		if v.Note != "" {
			what += ": " + v.Note
		}
		r.Failures = append(r.Failures, Item{At: v.At, Agent: v.Agent, What: fmt.Sprintf("%s (%d min)", what, Minutes["failed E2E"])})
	}
	for _, e := range in.Events.Events {
		if e.Kind == spec.SpoolTurnError {
			r.Failures = append(r.Failures, Item{At: e.TS, Agent: e.Agent, What: "a turn failed: " + orDash(e.Str("error"))})
		}
	}
	for _, a := range in.Agents {
		if a.State == contract.StoppedUnexpectedly {
			r.Failures = append(r.Failures, Item{Agent: a.Name, What: "stopped unexpectedly: no clean stand-down since its last start"})
		}
	}
}

// stallNotices counts the stall notices each roster agent was told, and the replies. A notice
// to a channel that is no roster agent (the operator's) has no reply in the spool and is left
// to Stalls. A reply is the lead's first message to the stalled agent after the notice.
func (r *Report) stallNotices(in Inputs) {
	lead := map[string]bool{}
	for _, a := range in.Agents {
		lead[a.Name] = true
	}
	by := map[string]*StallNotices{}
	var order []string
	seen := map[string]bool{}
	for _, e := range in.Events.Events {
		to := e.Str("to")
		if e.Kind != spec.SpoolNotified || e.Str("finding") != watch.Stalled || !lead[to] {
			continue
		}
		key := e.Agent + "\x00" + to + "\x00" + e.Str("since")
		if seen[key] {
			continue
		}
		seen[key] = true
		c := by[to]
		if c == nil {
			c = &StallNotices{Lead: to}
			by[to] = c
			order = append(order, to)
		}
		c.Notices++
		for _, m := range in.Events.Events {
			if m.Kind != spec.SpoolMessageSent || m.Agent != to || !m.TS.After(e.TS) || firstWord(m.Str("to")) != e.Agent {
				continue
			}
			c.Answered++
			text, ok := m.Data["text"].(string)
			switch {
			case !ok:
				c.Unread++
			case strings.Contains(strings.ToLower(text), NotBlockedPhrase):
				c.NotBlocked++
			}
			break
		}
	}
	slices.Sort(order)
	for _, l := range order {
		r.StallNotices = append(r.StallNotices, *by[l])
	}
}

// firstWord is the name in a recipient that may carry a ref ("hub [ref]").
func firstWord(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

func (r *Report) stalls(in Inputs) {
	r.stallNotices(in)
	seen := map[string]bool{}
	for _, e := range in.Events.Events {
		if e.Kind != spec.SpoolNotified {
			continue
		}
		key := e.Agent + e.Str("finding") + e.Str("since")
		if seen[key] {
			continue
		}
		seen[key] = true
		what := e.Str("finding")
		if d := e.Str("detail"); d != "" {
			what += ": " + d
		}
		r.Stalls = append(r.Stalls, Item{At: e.TS, Agent: e.Agent, What: what + ", told " + e.Str("to")})
	}
	for _, f := range in.Findings {
		// The trust dialog is a person's to answer, listed under Needs you,
		// and is no stall. The item names the agent once.
		if f.Kind == watch.WaitingTrust {
			continue
		}
		r.Stalls = append(r.Stalls, Item{At: f.Since, Agent: f.Agent, What: "still " + strings.TrimPrefix(f.Line(in.Now), f.Agent+" ")})
	}
}

func (r *Report) refusals(in Inputs) {
	by := map[string]*Refusal{}
	var order []string
	for _, e := range in.Events.Events {
		if e.Kind != spec.SpoolGuardDecision || e.Str("decision") != "deny" {
			continue
		}
		k := e.Str("guard") + "|" + e.Agent
		if by[k] == nil {
			by[k] = &Refusal{Guard: e.Str("guard"), Agent: e.Agent}
			order = append(order, k)
		}
		x := by[k]
		x.Count++
		x.Last, x.Reason = e.TS, e.Str("reason")
	}
	for _, k := range order {
		r.Refusals = append(r.Refusals, *by[k])
	}
}

func (r *Report) restarts(in Inputs) {
	last := map[string]string{}
	started := map[string]bool{}
	for _, e := range in.Events.Events {
		if e.Kind != spec.SpoolSessionStart || e.Agent == "" {
			continue
		}
		src := e.Str("source")
		if src == "compact" || src == "clear" {
			continue // the same process: no restart
		}
		cfg := e.Str("config")
		if started[e.Agent] {
			rs := Restart{Agent: e.Agent, At: e.TS, Source: src, From: last[e.Agent], To: cfg}
			if in.Fields != nil && rs.From != "" && rs.To != "" && rs.From != rs.To {
				rs.Fields = in.Fields(e.Agent, rs.From, rs.To)
			}
			r.Restarts = append(r.Restarts, rs)
		}
		started[e.Agent], last[e.Agent] = true, cfg
	}
}

func (r *Report) roles(in Inputs) {
	by := map[string]*Role{}
	var order []string
	peak := map[string]int64{}
	sampled := map[string]bool{}
	for _, e := range in.Events.Events {
		if e.Kind != spec.SpoolSample {
			continue
		}
		if n, ok := e.Data["footprint"].(float64); ok {
			sampled[e.Agent] = true
			peak[e.Agent] = max(peak[e.Agent], int64(n))
		}
	}
	for _, a := range in.Agents {
		role := a.Kind
		if by[role] == nil {
			by[role] = &Role{Role: role, Agents: []string{}}
			order = append(order, role)
		}
		x := by[role]
		x.Agents = append(x.Agents, a.Name)
		if in.SpansErr != "" {
			x.TokensUnread = append(x.TokensUnread, a.Name)
		} else {
			sp := in.Spans[a.Name]
			x.Tokens.Input += sp.Input
			x.Tokens.Output += sp.Output
			x.Tokens.CacheRead += sp.CacheRead
			x.Tokens.CacheWrite += sp.CacheWrite
			x.CallsUnread += sp.Unread
		}
		if sampled[a.Name] {
			sum := peak[a.Name]
			if x.RAMPeak != nil {
				sum += *x.RAMPeak
			}
			x.RAMPeak = &sum
		}
	}
	for _, k := range order {
		r.Roles = append(r.Roles, *by[k])
	}
	if len(sampled) == 0 && len(in.Agents) > 0 {
		r.Unread = append(r.Unread, "RAM per role: no resource sample among the events of the span")
	}
}

func (r *Report) queue(in Inputs) {
	open := map[string]int{}
	for _, e := range in.Events.Events {
		switch e.Kind {
		case spec.SpoolQueueHeld:
			if _, ok := open[e.Agent]; ok {
				continue
			}
			open[e.Agent] = len(r.QueueWaits)
			r.QueueWaits = append(r.QueueWaits, Wait{Agent: e.Agent, Held: e.TS, Why: e.Str("why")})
		case spec.SpoolQueueAdmitted:
			if i, ok := open[e.Agent]; ok {
				at := e.TS
				r.QueueWaits[i].Admitted = &at
				delete(open, e.Agent)
			}
		}
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
