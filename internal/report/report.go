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

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/spool"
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
	"failed E2E":            10,
	"stopped unexpectedly":  5,
	"waiting for E2E":       1,
	"config changed":        1,
}

// An Agent is one roster agent as status read it at the report's end.
type Agent struct {
	Name, Kind, Parent string
	State              contract.State
	Note               string
	// Tokens is the agent's transcript, nil when not read, with why.
	Transcript    *spec.TranscriptFile
	TranscriptErr string
	// ConfigFields are the fields changed since its start, nil for none
	// or unread.
	ConfigFields []string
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
	Events     spool.Read
	EventsErr  string
	// Runs are runs.jsonl's lines in the span, as text.
	Runs []string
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
	// TokensUnread are the agents whose transcripts were not read.
	TokensUnread []string `json:"tokensUnread,omitempty"`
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
	NeedsYou      []Need         `json:"needsYou"`
	ReviewMinutes int            `json:"reviewMinutes"`
	E2E           E2E            `json:"e2e"`
	Failures      []Item         `json:"failures"`
	Stalls        []Item         `json:"stalls"`
	StallNotices  []StallNotices `json:"stallNotices"`
	Refusals      []Refusal      `json:"refusals"`
	Restarts      []Restart      `json:"restarts"`
	Roles         []Role         `json:"roles"`
	QueueWaits    []Wait         `json:"queueWaits"`
	Unread        []string       `json:"unread"`
	Disk          []string       `json:"-"`
}

// Build is the report over in.
func Build(in Inputs) Report {
	r := Report{Schema: Schema, Project: in.Project, Since: in.Since, Until: in.Now, NeedsYou: []Need{}, Failures: []Item{}, Stalls: []Item{}, StallNotices: []StallNotices{},
		Refusals: []Refusal{}, Restarts: []Restart{}, Roles: []Role{}, QueueWaits: []Wait{}, Unread: []string{},
		E2E: E2E{Proven: []spec.Verdict{}, Waiting: []spec.Verdict{}, Failed: []spec.Verdict{}}}
	if in.EventsErr != "" {
		r.Unread = append(r.Unread, "the spool: "+in.EventsErr)
	}
	r.Unread = append(r.Unread, in.Events.Unread...)
	if in.Events.Torn > 0 {
		r.Unread = append(r.Unread, english.Plural(in.Events.Torn, "spool line", "")+" torn, skipped")
	}
	r.e2e(in)
	r.failures(in)
	r.stalls(in)
	r.refusals(in)
	r.restarts(in)
	r.roles(in)
	r.queue(in)
	r.needs(in)
	r.inZone(in.Now.Location())
	r.Disk = in.Disk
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
	for _, l := range [][]Item{r.Failures, r.Stalls} {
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
	// Only what a person can do now (state.NeedOf), the view's rule: a
	// stall, a crash, a failed or waiting E2E and an old config each have
	// their own section.
	waits := map[string]bool{}
	for _, a := range in.Agents {
		if _, ok := state.NeedOf(a.State, a.Note); ok {
			waits[a.Name] = true
		}
	}
	// The trust dialog is NeedOf's trust step, which no record may show.
	for _, f := range in.Findings {
		if waits[f.Agent] || f.Kind == watch.WaitingTrust {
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
	var msgs []spec.Verdict
	rd, rdErr := spec.WiredTranscripts()
	for _, a := range in.Agents {
		if a.Transcript == nil {
			continue
		}
		lost := 0
		for _, s := range a.Transcript.Sent {
			if s.At.Before(in.Since) || s.At.After(in.Now) {
				continue
			}
			text, ok := "", false
			if rdErr == nil {
				text, ok = rd.SentText(a.Transcript, s)
			}
			if !ok {
				// the line moved or went since it was read: a verdict in it
				// is not seen, and said so
				lost++
				continue
			}
			for _, v := range r.verdicts(read, text, "a message from "+a.Name+" to "+s.To) {
				v.At = s.At
				msgs = append(msgs, v)
			}
		}
		if lost > 0 {
			r.Unread = append(r.Unread, english.Plural(lost, "message", "")+" from "+a.Name+" could not be read again for its verdicts")
		}
	}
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
		if e.Kind == spool.TurnError {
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
		if e.Kind != spool.Notified || e.Str("finding") != watch.Stalled || !lead[to] {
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
			if m.Kind != spool.MessageSent || m.Agent != to || !m.TS.After(e.TS) || firstWord(m.Str("to")) != e.Agent {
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
		if e.Kind != spool.Notified {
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
		if e.Kind != spool.GuardDecision || e.Str("decision") != "deny" {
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

// restartLine is runs.jsonl's restart. Nothing writes one, so every
// restart it reads comes from the spool's session.start.
var restartLine = regexp.MustCompile(`restarted ([a-z][a-z0-9-]{0,39}): config ([0-9a-f]{7,12}) → ([0-9a-f]{7,12})`)

func (r *Report) restarts(in Inputs) {
	last := map[string]string{}
	started := map[string]bool{}
	for _, e := range in.Events.Events {
		if e.Kind != spool.SessionStart || e.Agent == "" {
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
	for _, l := range in.Runs {
		if m := restartLine.FindStringSubmatch(l); m != nil {
			dup := slices.ContainsFunc(r.Restarts, func(x Restart) bool {
				return x.Agent == m[1] && strings.HasPrefix(x.From, m[2]) && strings.HasPrefix(x.To, m[3])
			})
			if !dup {
				r.Restarts = append(r.Restarts, Restart{Agent: m[1], Source: "runs.jsonl", From: m[2], To: m[3]})
			}
		}
	}
}

func (r *Report) roles(in Inputs) {
	by := map[string]*Role{}
	var order []string
	peak := map[string]int64{}
	sampled := map[string]bool{}
	for _, e := range in.Events.Events {
		if e.Kind != spool.Sample {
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
		if a.Transcript == nil {
			x.TokensUnread = append(x.TokensUnread, a.Name)
		} else {
			from, to := in.Since.Unix()/60, in.Now.Unix()/60
			for m, v := range a.Transcript.Minutes {
				if m >= from && m <= to {
					x.Tokens.Input += v.Tokens.Input
					x.Tokens.Output += v.Tokens.Output
					x.Tokens.CacheRead += v.Tokens.CacheRead
					x.Tokens.CacheWrite += v.Tokens.CacheWrite
				}
			}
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
		r.Unread = append(r.Unread, "RAM per role: no resource sample in the spool for the span (the sampler is register G-031)")
	}
}

func (r *Report) queue(in Inputs) {
	open := map[string]int{}
	for _, e := range in.Events.Events {
		switch e.Kind {
		case spool.QueueHeld:
			if _, ok := open[e.Agent]; ok {
				continue
			}
			open[e.Agent] = len(r.QueueWaits)
			r.QueueWaits = append(r.QueueWaits, Wait{Agent: e.Agent, Held: e.TS, Why: e.Str("why")})
		case spool.QueueAdmitted:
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
