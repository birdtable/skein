// Package watch finds the agents that need someone overnight and tells the agent's lead, through
// skein's inbox, and the operator, through the notifier: waiting on a
// person, whether for input or for a permission, and stalled, an
// instruction followed by no tool step while not waiting. It reads the
// runtime's own state (`claude agents --json`'s status and waitingFor)
// and the hook events, acts on nothing, types nothing, and is
// called by the reconcile's round, never by the hook.
package watch

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The kinds of finding.
const (
	WaitingInput      = "waiting on input"
	WaitingPermission = "waiting on permission"
	// Waiting is a wait whose reason the runtime did not say: the records
	// carry no waitingFor, so it is neither input nor permission.
	Waiting = "waiting on a person"
	// WaitingTrust is an agent at Claude's trust dialog: no hook
	// fires there and Claude pushes nothing, so the operator is told at once.
	WaitingTrust = "waiting on trust"
	Stalled      = "stalled"
	Silent       = "silent"
	HookSilent   = "hook not firing"
	// Outside is an agent whose conversation a process skein did not start
	// holds: no hook runs in it, so its notes wait.
	Outside = "held outside skein"
	// HostFault is the machine itself failing a call skein's controls lean
	// on: its user lookup or launchd. It is no agent's: Agent is
	// "host", and only the operator is told.
	HostFault = "fault"
	// NoteHeld is a note that has waited in an agent's inbox past
	// Thresholds.HeldAfter: the sender and the lead are told it has not
	// arrived.
	NoteHeld = "has notes not delivered"
	// DiskWait is an agent whose skein job waits below the machine's disk
	// floor: its lead is told once while it lasts.
	DiskWait = "has a job waiting below the disk floor"
	// ContextNear is an agent whose context stands past its context_warn
	// share: it is told once each climb, so it writes its queue state down
	// before compaction rather than after. Nobody else is.
	ContextNear = spec.ContextNearWords
	// ContextStuck is such an agent gone wrong: past its limit, or not
	// compacted contextGrace after its warning began. Its lead is told, and
	// nobody further up, once in contextQuiet however often it compacts.
	ContextStuck = "not compacted"
	// RestartBound is an agent the restart bound holds: it went down by
	// itself after each of its last starts, and no round starts it again
	// until skein start does. Its lead is told once a hold.
	RestartBound = "held by the restart bound"
	// RosterStuck is a roster clone the round has left behind its origin
	// for one cause round after round: no agent's, Agent is "roster", and
	// the roster's top agents are told once a cause.
	RosterStuck = "clone not fast-forwarded"
	// RoundsFailing is a fleet whose rounds in the Engine's worker fail
	// one after another, so nothing of it is started, stopped or told: no
	// agent's, Agent is "rounds", and the roster's top agents are told once
	// a spell of failures, whatever its reasons.
	RoundsFailing = "failing"
	// RunLogStuck is a fleet whose held run-log lines are not written: Agent
	// is "runlog", and the lead of an agent whose line waits is told once a
	// spell.
	RunLogStuck = "not written"
)

// Thresholds are when a quiet agent becomes a finding.
type Thresholds struct {
	// StallAfter is how long after an instruction with no tool step, or
	// a working step with no event, before an agent is stalled.
	StallAfter time.Duration
	// WaitAfter is how long an agent waits on a person before the
	// operator is pushed: before it, Claude's own push has it.
	WaitAfter time.Duration
	// HeldAfter is how long a note may wait in an inbox before its sender
	// and the agent's lead are told. 0 tells nothing.
	HeldAfter time.Duration
	// RetryGap is how long after a failed turn before skein continues it,
	// and Retries how many failed turns in a row it continues before the
	// lead is told instead (machine.toml's [notify]).
	RetryGap time.Duration
	Retries  int
	// ResumeAfter is how long past the reset of the limit that ended a
	// turn before skein continues it (machine.toml's limit_resume_after).
	ResumeAfter time.Duration
}

// Defaults are 15 and 10 minutes, 5 for a held note, a failed turn
// continued after 2 minutes, 3 times in a row, and a limited one 5 minutes
// past its reset.
var Defaults = Thresholds{StallAfter: 15 * time.Minute, WaitAfter: 10 * time.Minute, HeldAfter: 5 * time.Minute, RetryGap: 2 * time.Minute, Retries: 3, ResumeAfter: 5 * time.Minute} //nolint:gochecknoglobals // a value read, never written: the thresholds machine.toml leaves unset

// An Agent is one roster agent as status reads it now.
type Agent struct {
	Name, Kind, Parent string
	State              contract.State
	// Note is the runtime's word on a wait: the list's waitingFor.
	Note string
	// Session is the session id the binding or the list holds, "" when
	// unread: the events read are that session's.
	Session string
	// Started is when skein last started the agent, zero when unread. With
	// no Session it bounds the events read: an earlier session's are not
	// this start's, and a wait nothing has yet spoken of dates from it.
	Started time.Time
	// Inbox is how many of skein's notes wait for it, not yet delivered;
	// nil when the inbox could not be read.
	Inbox *int
	// Held is the notes waiting in its inbox: how many, since when the
	// oldest, and from whom (only roster agents are told).
	Held      int
	HeldSince time.Time
	HeldFrom  []string
	// Jobs is how many of the machine's job slots it holds or waits for,
	// and JobsUnread says a job's slots could not be read: unread, never
	// none.
	Jobs       int
	JobsUnread bool
	// EventsUnread says the round's events could not be read: what the
	// events would say (silence, a stall, a limit) is judged from none.
	EventsUnread bool
	// DiskWait is whether one of its jobs waits on the disk floor.
	DiskWait bool
	// ContextPast is when its context's warning began, zero while it has
	// not: the climb passed its warning's share, or came within
	// spec.ContextWarnLead of its limit at the rate it rose, whichever came
	// first. PastShare says whether it stands past the share now;
	// ContextWords is its context as status says it, its minutes left with
	// it where its rate is read, and WarnShare that share in percent.
	ContextPast time.Time
	PastShare   bool
	// PastLimit says its context stands at its limit or past it.
	PastLimit    bool
	ContextWords string
	WarnShare    int
	// ContextLeft is the time left of its limit at the rate it rises now,
	// and LeftRead whether the rate and the use are read: the minutes the
	// warning names are only the agent's while ContextLeft is within them.
	ContextLeft time.Duration
	LeftRead    bool
	// ContextUnread says the round did not read its context, and RiseUnread
	// that it read the context and not the replies that date its warning.
	ContextUnread bool
	RiseUnread    bool
	// IdleSince is when an idle session went idle, from its record: zero
	// where it is not idle or that was not read.
	IdleSince time.Time
	// LimitUntil is a limited agent's reset as its account's windows say it
	// now: zero where it is unread, and once the window has reset.
	LimitUntil time.Time
}

// A Finding is one agent needing someone, from Since.
type Finding struct {
	Agent  string    `json:"agent"`
	Kind   string    `json:"kind"`
	Since  time.Time `json:"since,omitzero"`
	Detail string    `json:"detail"`
	// Lead is who is told in the session: the agent's parent, "" when that
	// is the operator.
	Lead string `json:"lead,omitempty"`
	// Operator is whether the operator is pushed now.
	Operator bool `json:"operator"`
	// Senders are the other agents told, besides the lead: who wrote the
	// notes a held-note finding is about, or who pushed the pull request a
	// CI run's is about.
	Senders []string `json:"senders,omitempty"`
	// Run is the CI run a CI run's finding is about, owner/name/<id>: one
	// episode a run, whenever two end.
	Run string `json:"run,omitempty"`
	// Until is the reset a limit's record keeps: one record a reset read.
	Until time.Time `json:"until,omitzero"`
	// Item and ItemBudget are the work item an item budget's finding is
	// about and the budget it came to warn_at of: one episode an item and
	// budget, told once.
	Item       string `json:"item,omitempty"`
	ItemBudget int64  `json:"-"`
	// Spell, when set, dates the episode in Since's place: a lead's idle is
	// told once for its team's wait, not once for each of its own idles.
	Spell time.Time `json:"-"`
	// Wait is the wait a CI wait's finding answers: Round removes it once the
	// finding is told, and keeps it while a post has failed.
	Wait *spec.Wait `json:"-"`
	// red is the runs a red run under load's finding counts, which Round
	// puts together for a lead with several (oneRedRunNote).
	red redRuns
}

// Key is the finding's episode: one push per agent, kind and start.
func (f Finding) Key() string {
	at := f.Since
	if !f.Spell.IsZero() {
		at = f.Spell
	}
	key := f.Agent + "|" + f.Kind + "|" + at.UTC().Format(time.RFC3339)
	if f.Run != "" {
		key += "|" + f.Run
	}
	if !f.Until.IsZero() {
		key += "|" + f.Until.UTC().Format(time.RFC3339)
	}
	if f.Item != "" {
		key += "|" + f.Item + "|" + strconv.FormatInt(f.ItemBudget, 10)
	}
	return key
}

// told are the agents the finding is posted to: the lead, then the senders.
func (f Finding) told() []string {
	var out []string
	if f.Lead != "" {
		out = append(out, f.Lead)
	}
	for _, n := range f.Senders {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// Line is the finding as a person reads it.
func (f Finding) Line(now time.Time) string {
	s := f.Agent + " " + f.Kind
	// Under a minute is no duration to give: a finding that new says its kind alone.
	if d := now.Sub(f.Since); !f.Since.IsZero() && !isCI(f.Kind) && f.Kind != Question && f.Kind != Refused && f.Kind != Deaf && d.Round(time.Minute) >= time.Minute {
		s += " for " + Minutes(d)
	}
	if f.Detail != "" {
		s += ": " + f.Detail
	}
	return s
}

// Minutes is d as "22m" or "3h05m".
func Minutes(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 60 {
		return fmt.Sprintf("%dm", max(m, 0))
	}
	return fmt.Sprintf("%dh%02dm", m/60, m%60)
}

// Assess is a's findings now, from its state and its session's events,
// oldest first.
func Assess(a Agent, events []spec.SpoolEvent, now time.Time, th Thresholds) []Finding {
	return slices.Concat(heldFinding(a, now, th), deafFinding(a, events, now), diskFinding(a), contextFindings(a, now), questionFindings(a, events),
		refusedFindings(a, events), shareFinding(a, events, now), assessState(a, events, now, th))
}

// ClimbUnread is whether the round can't say that a's climb has ended: its
// state was not read, or it runs and its context or its rise was not.
func (a Agent) ClimbUnread() bool {
	return a.State == contract.Unknown || a.State.Running() && (a.ContextUnread || a.RiseUnread)
}

// contextGrace is how long after its warning began an agent may go without
// compacting before its lead hears of it, and contextQuiet how long the
// lead is then told no more of it.
const (
	contextGrace = spec.ContextWarnLead
	contextQuiet = time.Hour
)

// oneEpisode dates a finding that is the same episode whenever it began:
// its row, while it is open, is what keeps it from being told again.
var oneEpisode = time.Unix(0, 0).UTC() //nolint:gochecknoglobals // a value read, never written

// contextFindings are the findings for an agent whose context is warned of:
// past its warning's share, or within spec.ContextWarnLead of its limit at
// the rate it rose, whichever came first. It is told one note for the climb,
// which Since dates from the first of the two, so the other coming later
// tells no one again; a compaction ends the climb, and the next is told
// again. Its lead hears only of one gone wrong (ContextStuck). Only a running
// session is warned of: one held, parked, exited or never started has a count
// that no longer moves and nothing to write before a compaction.
func contextFindings(a Agent, now time.Time) []Finding {
	if a.ContextPast.IsZero() || !a.State.Running() {
		return nil
	}
	warning := fmt.Sprintf("past its %d%% warning", a.WarnShare)
	if !a.PastShare {
		// The climb was dated when it came within the lead, and the rate
		// since may have fallen: the minutes are said only while they hold.
		warning = "came within " + Minutes(spec.ContextWarnLead) + " of its limit at an earlier rate"
		if a.LeftRead && a.ContextLeft <= spec.ContextWarnLead {
			warning = "within its " + Minutes(spec.ContextWarnLead) + " warning at this rate"
		}
	}
	out := []Finding{{Agent: a.Name, Kind: ContextNear, Since: a.ContextPast, Senders: []string{a.Name},
		Detail: fmt.Sprintf("%s, %s: write the queue state to the run log now, before compaction", a.ContextWords, warning)}}
	lead := a.Parent
	if lead == formation.Operator || lead == "" || !a.PastLimit && now.Sub(a.ContextPast) < contextGrace {
		return out
	}
	why := "warned and still not compacted"
	if a.PastLimit {
		why = "past its limit"
	}
	return append(out, Finding{Agent: a.Name, Kind: ContextStuck, Since: a.ContextPast, Spell: oneEpisode, Lead: lead,
		Detail: fmt.Sprintf("%s, %s: ask it to write its queue state to the run log and end its turn (%s %s %s \"...\" --apply), or stand it down (%s agent stop %s --apply)",
			a.ContextWords, why, names.Tool, names.Send, a.Name, names.Tool, a.Name)})
}

// heldFinding is the finding for notes waiting in a's inbox past
// th.HeldAfter, whatever state a is in: a stopped agent holds its notes by
// design, and its sender still needs to know they did not arrive.
// It says what skein does, and asks nothing of a person: it is told quiet.
func heldFinding(a Agent, now time.Time, th Thresholds) []Finding {
	// A working agent takes its notes when its turn ends: told then, and
	// only if they are still held once it is idle.
	if a.State == contract.Working || th.HeldAfter <= 0 || a.Held == 0 || a.HeldSince.IsZero() || now.Sub(a.HeldSince) < th.HeldAfter {
		return nil
	}
	lead := a.Parent
	if lead == formation.Operator {
		lead = ""
	}
	var from []string
	for _, n := range a.HeldFrom {
		if n != a.Name && n != lead {
			from = append(from, n)
		}
	}
	what := "1 note"
	if a.Held > 1 {
		what = fmt.Sprintf("%d notes", a.Held)
	}
	return []Finding{{Agent: a.Name, Kind: NoteHeld, Since: a.HeldSince, Lead: lead, Operator: lead == "", Senders: from,
		Detail: what + ", the oldest written " + a.HeldSince.UTC().Format("15:04Z") + "; skein hands them over when the agent's session takes them or when it next starts"}}
}

// diskFinding is the finding for a job of a waiting on the disk floor. It has
// no Since, so its episode lasts as long as the finding does.
func diskFinding(a Agent) []Finding {
	if !a.DiskWait {
		return nil
	}
	lead := a.Parent
	if lead == formation.Operator {
		lead = ""
	}
	return []Finding{{Agent: a.Name, Kind: DiskWait, Lead: lead, Operator: lead == "", Detail: "skein prune lists what may go"}}
}

// assessState is a's findings from its state and its session's events.
func assessState(a Agent, events []spec.SpoolEvent, now time.Time, th Thresholds) []Finding {
	lead := a.Parent
	if lead == formation.Operator {
		lead = ""
	}
	mine := eventsOf(a, events)
	var out []Finding
	if a.State == contract.WaitingOnYou && strings.HasPrefix(a.Note, contract.NeedTrust) {
		return []Finding{{Agent: a.Name, Kind: WaitingTrust, Lead: lead, Operator: true,
			Detail: a.Note + ": start claude there once, accept the folder, then /exit"}}
	}
	if a.State == contract.WaitingOnYou {
		kind, need := WaitingInput, needOf(a.Note)
		switch {
		case slices.Contains(contract.PermissionWaits, need):
			kind = WaitingPermission
		case a.Note == "":
			kind = Waiting
		}
		since := waitSince(a, mine)
		f := Finding{Agent: a.Name, Kind: kind, Lead: lead, Detail: orNote(a.Note, "the runtime did not say on what")}
		switch {
		case need == dialogOpen:
			f.Detail = dialogDetail(since) + kindOf(a)
		case kind == WaitingPermission && since != nil && since.Str("call") != "" && !strings.Contains(f.Detail, since.Str("call")):
			f.Detail += " for " + since.Str("call") // what it asks, so the lead can send it another route
		}
		switch {
		case since != nil:
			f.Since = since.TS
			f.Operator = now.Sub(since.TS) >= th.WaitAfter
		case datedByStart(a):
			f.Since = a.Started
			f.Operator = now.Sub(a.Started) >= th.WaitAfter
		}
		return append(out, f)
	}
	if !a.State.Running() || a.EventsUnread {
		return nil // unread events are not silence (R5)
	}
	if len(mine) == 0 {
		return []Finding{{Agent: a.Name, Kind: HookSilent, Lead: lead, Operator: true,
			Detail: "alive, and no hook event recorded: the session may sit at a trust dialog or run without skein's plugin"}}
	}
	if Limited(a) {
		// at the account's limit until its reset: a record of the reset,
		// and its continue once the reset has passed
		return limitFindings(a, mine, now, th)
	}
	if f, ok := stalled(a, mine, now, th); ok && !waitingIdle(a) {
		f.Lead = lead
		out = append(out, f)
	} else if f, ok := silent(a, mine, now, th); ok {
		f.Lead = lead
		out = append(out, f)
	}
	return append(out, turnFindings(a, mine, now, th, lead)...)
}

// eventsOf is a's own of events: its session's where both name one, and
// those since its start where it has none. Its own are most often a run at
// the end of an agent's events, its session's or those since its start,
// and that run is handed back as it is, cut to its length, with no copy.
func eventsOf(a Agent, events []spec.SpoolEvent) []spec.SpoolEvent {
	own := func(e spec.SpoolEvent) bool {
		return e.Agent == a.Name && (a.Session == "" || e.Session == "" || e.Session == a.Session) &&
			(a.Session != "" || a.Started.IsZero() || !e.TS.Before(a.Started))
	}
	run := len(events)
	for run > 0 && own(events[run-1]) {
		run--
	}
	if !slices.ContainsFunc(events[:run], own) {
		return slices.Clip(events[run:])
	}
	mine := events[:0:0]
	for _, e := range events {
		if own(e) {
			mine = append(mine, e)
		}
	}
	return mine
}

// waitingIdle is an agent the runtime says is not busy, with no note of
// skein's waiting for it: a hub or a lead at its prompt for the next
// message is doing its job, and an instruction it answered without a tool
// is not a stall. An agent at its prompt with a note it never took,
// or whose inbox did not read, can still be stalled; a busy one always can.
func waitingIdle(a Agent) bool {
	return a.State != contract.Working && a.Inbox != nil && *a.Inbox == 0
}

// stalled is an instruction from another session, then no tool step, no
// message sent and no turn end for StallAfter, while not waiting.
// Assess holds it to an agent that is busy, or idle with a note waiting.
func stalled(a Agent, ev []spec.SpoolEvent, now time.Time, th Thresholds) (Finding, bool) {
	at := -1
	for i, e := range ev {
		if e.Kind == spec.SpoolTurnStart && e.Str("from") != "" {
			at = i
		}
	}
	if at < 0 {
		return Finding{}, false
	}
	in := ev[at]
	for _, e := range ev[at+1:] {
		switch e.Kind {
		// A turn that ended answered it, in text alone or by handing off
		// to background tasks; one the API failed is a failed turn's
		// finding (turnFindings), not a stall.
		case spec.SpoolToolBefore, spec.SpoolToolAfter, spec.SpoolToolFailed, spec.SpoolMessageSent, spec.SpoolSubagentStart, spec.SpoolTurnEnd, spec.SpoolTurnError:
			return Finding{}, false
		case spec.SpoolAttention:
			if e.Str("why") != "idle" {
				return Finding{}, false
			}
		}
	}
	if now.Sub(in.TS) < th.StallAfter {
		return Finding{}, false
	}
	return Finding{Agent: a.Name, Kind: Stalled, Since: in.TS, Operator: true,
		Detail: fmt.Sprintf("an instruction from %s at %s, then no tool step, no message and no turn end", in.Str("from"), in.TS.UTC().Format("15:04Z"))}, true
}

// silent is a working agent with no event for StallAfter and no background
// task listed at its last turn end: it names the step it is on.
func silent(a Agent, ev []spec.SpoolEvent, now time.Time, th Thresholds) (Finding, bool) {
	if a.State != contract.Working {
		return Finding{}, false
	}
	last := ev[len(ev)-1]
	if now.Sub(last.TS) < th.StallAfter {
		return Finding{}, false
	}
	if end := lastOf(ev, spec.SpoolTurnEnd); end != nil {
		if n, ok := end.Data["background_tasks"].(float64); ok && n > 0 {
			return Finding{}, false
		}
	}
	step := "no step"
	if last.Kind == spec.SpoolToolBefore {
		step = strings.TrimSpace(last.Str("tool") + " " + last.Str("target"))
	}
	return Finding{Agent: a.Name, Kind: Silent, Since: last.TS, Operator: true, Detail: "working, and nothing since: " + step}, true
}

// StallDue is when a's stall or silence comes due with nothing else
// happening: the unanswered instruction's time, or the last event's for a
// working agent, plus th.StallAfter, as assessState would find it. Zero
// where neither waits on a time after now: an event that comes first moves
// the round anyway, and one already due has been found.
func StallDue(a Agent, events []spec.SpoolEvent, now time.Time, th Thresholds) time.Time {
	if a.State == contract.WaitingOnYou || !a.State.Running() || a.EventsUnread || Limited(a) {
		return time.Time{}
	}
	mine := eventsOf(a, events)
	if len(mine) == 0 {
		return time.Time{}
	}
	// with no threshold, each says whether its episode is open at all, and
	// from when
	var due time.Time
	if f, ok := stalled(a, mine, now, Thresholds{}); ok && !waitingIdle(a) {
		due = f.Since.Add(th.StallAfter)
	}
	if f, ok := silent(a, mine, now, Thresholds{}); ok {
		if t := f.Since.Add(th.StallAfter); due.IsZero() || t.Before(due) {
			due = t
		}
	}
	if !due.After(now) {
		return time.Time{}
	}
	return due
}

// waitSince is the attention event a's wait is dated by, nil for none. A
// wait skein read from the pane (contract.AtDialog) has none: the session's
// events did not tell it, and dating it by them would give a new episode,
// and a new note, with nothing changed.
func waitSince(a Agent, mine []spec.SpoolEvent) *spec.SpoolEvent {
	if a.Note == contract.AtDialog {
		return nil
	}
	return lastOf(mine, spec.SpoolAttention)
}

// datedByStart is whether a's wait, with no attention event, began with its
// start: it has no session yet, or skein read the wait from its pane.
func datedByStart(a Agent) bool {
	return (a.Session == "" || a.Note == contract.AtDialog) && !a.Started.IsZero()
}

// waitDue is when a's wait on a person reaches the operator, th.WaitAfter
// past its attention event, or past its start where it has no session yet,
// as assessState tells it. Zero where a waits on no person, or where its
// wait is not dated.
func waitDue(a Agent, events []spec.SpoolEvent, th Thresholds) time.Time {
	if a.State != contract.WaitingOnYou || strings.HasPrefix(a.Note, contract.NeedTrust) {
		return time.Time{}
	}
	if since := waitSince(a, eventsOf(a, events)); since != nil {
		return since.TS.Add(th.WaitAfter)
	}
	if datedByStart(a) {
		return a.Started.Add(th.WaitAfter)
	}
	return time.Time{}
}

// heldDue is when a's held notes are told, th.HeldAfter past the oldest,
// as heldFinding tells them. Zero where none is held, or a works, which
// takes them as its turn ends.
func heldDue(a Agent, th Thresholds) time.Time {
	if a.State == contract.Working || th.HeldAfter <= 0 || a.Held == 0 || a.HeldSince.IsZero() {
		return time.Time{}
	}
	return a.HeldSince.Add(th.HeldAfter)
}

// continueDue is when skein's continue to a comes due, and why: th.ResumeAfter
// past its account's reset where its last turn ended on the limit
// (limitFindings), th.RetryGap past a turn the API failed while the run is
// within th.Retries (turnFindings). Zero where neither waits on a time.
func continueDue(a Agent, events []spec.SpoolEvent, now time.Time, th Thresholds) (time.Time, string) {
	if a.State == contract.WaitingOnYou || !a.State.Running() || a.EventsUnread {
		return time.Time{}, ""
	}
	mine := eventsOf(a, events)
	if len(mine) == 0 {
		return time.Time{}, ""
	}
	if Limited(a) {
		limit, ok := lastLimit(mine)
		if !ok {
			return time.Time{}, ""
		}
		until := keptUntil(mine, limit.TS)
		if a.LimitUntil.After(until) {
			until = a.LimitUntil
		}
		if until.IsZero() {
			return time.Time{}, "" // a reset never read gets no continue (R5)
		}
		return until.Add(th.ResumeAfter), "reaches its limit's reset and resume_after"
	}
	// a gap ahead, the continue is found if the failed turn waits on one at all
	for _, f := range turnFindings(a, mine, now.Add(th.RetryGap), th, "") {
		if f.Kind == TurnContinue {
			return f.Since.Add(th.RetryGap), "reaches turn_retry_gap after a failed turn"
		}
	}
	return time.Time{}, ""
}

func lastOf(ev []spec.SpoolEvent, kind string) *spec.SpoolEvent {
	for i := len(ev) - 1; i >= 0; i-- {
		if ev[i].Kind == kind {
			return &ev[i]
		}
	}
	return nil
}

// needOf is what a waiting agent's note says it waits on: its first part,
// before the notes status adds after a semicolon (what the prompt asks for,
// a resumed session, held notes).
func needOf(note string) string {
	need, _, _ := strings.Cut(note, ";")
	return need
}

// dialogOpen is the runtime's own waitingFor for a session it believes sits
// at a dialog. A hook's attention event can say it does not.
const dialogOpen = "dialog open"

// dialogDetail is what skein knows of the wait the runtime calls a dialog:
// the last attention event's reason, in skein's words, with the hook's type
// and, for a permission, the tool. "dialog open" stands only when no event
// says otherwise, and an event of no known reason says its type is unread,
// never a dialog.
func dialogDetail(attn *spec.SpoolEvent) string {
	if attn == nil {
		return "the runtime says a dialog is open; no hook event says which (type unread)"
	}
	typ := attn.Str("type")
	with := ""
	if typ != "" {
		with = " (" + typ + ")"
	}
	switch attn.Str("why") {
	case "idle":
		return "idle at its prompt" + with + ", not at a dialog"
	case "permission":
		if c := attn.Str("call"); c != "" {
			return "permission prompt for " + c + with
		}
		if t := attn.Str("tool"); t != "" {
			return "permission prompt for " + t + with
		}
		return "permission prompt" + with
	case "question":
		return "asking a question" + with
	case "elicitation":
		return "an elicitation dialog" + with
	}
	if typ != "" {
		return "waiting, hook type " + typ + " (not one skein knows)"
	}
	return "the runtime says a dialog is open; the hook's type is unread"
}

// kindOf is the agent's kind, for the lead told of a dialog: which kind of
// agent sits at it, said to be unread where the roster gave none.
func kindOf(a Agent) string {
	if a.Kind == "" {
		return "; its kind is unread"
	}
	return "; its kind is " + a.Kind
}

func orNote(s, def string) string {
	if s != "" {
		return s
	}
	return def
}

// OutsideFinding is the finding for an agent a start was refused for over a
// process outside skein, from the plan's reason. It carries no Since: the
// episode is one hold, told once to the lead and the operator.
func OutsideFinding(agent, parent, reason string) Finding {
	if parent == formation.Operator {
		parent = ""
	}
	return Finding{Agent: agent, Kind: Outside, Lead: parent, Operator: true, Detail: reason}
}

// RestartFinding is the finding for an agent the restart bound holds, from
// the plan's reason: told once to its lead, or to the operator where the
// operator leads it. Since, its last start, dates the hold, so a hold after
// another start is told again.
func RestartFinding(agent, parent, reason string, last time.Time) Finding {
	if parent == formation.Operator {
		return Finding{Agent: agent, Kind: RestartBound, Since: last, Operator: true, Detail: reason}
	}
	return Finding{Agent: agent, Kind: RestartBound, Since: last, Lead: parent, Detail: reason}
}

// HoldFinding is the finding for an agent a plan holds and its lead is told
// of once: the restart bound's, dated by its last start since, or, with no
// since, a start refused over a process outside skein.
func HoldFinding(agent, parent, reason string, since *time.Time) Finding {
	if since == nil {
		return OutsideFinding(agent, parent, reason)
	}
	return RestartFinding(agent, parent, reason, *since)
}

// RosterFinding is the finding for a roster clone the round leaves behind
// for one cause, from since, its first round, with detail the cause and
// its fix in words: told to tops, the roster's top agents, the first as
// its lead and the rest beside, once an episode.
func RosterFinding(tops []string, since time.Time, detail string) Finding {
	f := Finding{Agent: "roster", Kind: RosterStuck, Since: since, Detail: detail}
	if len(tops) > 0 {
		f.Lead, f.Senders = tops[0], slices.Clone(tops[1:])
	}
	return f
}

// RoundsFinding is the finding for a fleet whose rounds have failed since
// since, their first failure in a row, with detail the last one's reason:
// told to tops, the roster's top agents, the first as its lead and the
// rest beside, once a spell.
func RoundsFinding(tops []string, since time.Time, detail string) Finding {
	f := RosterFinding(tops, since, detail)
	f.Agent, f.Kind = "rounds", RoundsFailing
	return f
}

// RunLogFinding is the finding for run-log lines not written since since,
// with detail the last write's reason, told to leads as RosterFinding's.
func RunLogFinding(leads []string, since time.Time, detail string) Finding {
	f := RosterFinding(leads, since, detail)
	f.Agent, f.Kind = "runlog", RunLogStuck
	return f
}

// HostFinding is the finding for a fault of the machine itself, from
// detail, the fault in words: told once to the operator, until it clears.
func HostFinding(detail string) Finding {
	return Finding{Agent: "host", Kind: HostFault, Operator: true, Detail: detail}
}
