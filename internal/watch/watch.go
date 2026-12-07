// Package watch finds the agents that need someone overnight and tells the agent's lead, through
// skein's inbox, and the operator, through the notifier: waiting on a
// person, whether for input or for a permission, and stalled, an
// instruction followed by no tool step while not waiting. It reads the
// runtime's own state (`claude agents --json`'s status and waitingFor)
// and the spool's events, acts on nothing, types nothing, and is
// called by the reconcile's round, never by the hook.
package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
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
}

// Defaults are 15 and 10 minutes, and 5 for a held note.
var Defaults = Thresholds{StallAfter: 15 * time.Minute, WaitAfter: 10 * time.Minute, HeldAfter: 5 * time.Minute}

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
	// DiskWait is whether one of its jobs waits on the disk floor.
	DiskWait bool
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
	// Spell, when set, dates the episode in Since's place: a lead's idle is
	// told once for its team's wait, not once for each of its own idles.
	Spell time.Time `json:"-"`
	// Wait is the wait a CI wait's finding answers: Round removes it once the
	// finding is told, and keeps it while a post has failed (#3591).
	Wait *spec.Wait `json:"-"`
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

// mark is to's key in the ledger beside the finding's: the lead's keeps its
// old name, so an episode open across an upgrade is not told twice.
func (f Finding) mark(to string) string {
	if to == f.Lead {
		return "|lead"
	}
	return "|to:" + to
}

// Line is the finding as a person reads it.
func (f Finding) Line(now time.Time) string {
	s := f.Agent + " " + f.Kind
	if !f.Since.IsZero() && !isCI(f.Kind) {
		s += " for " + Minutes(now.Sub(f.Since))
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
	return append(append(heldFinding(a, now, th), diskFinding(a)...), assessState(a, events, now, th)...)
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
		kind := WaitingInput
		switch {
		case slices.Contains(contract.PermissionWaits, a.Note):
			kind = WaitingPermission
		case a.Note == "":
			kind = Waiting
		}
		since := lastOf(mine, spec.SpoolAttention)
		f := Finding{Agent: a.Name, Kind: kind, Lead: lead, Detail: orNote(a.Note, "the runtime did not say on what")}
		if a.Note == dialogOpen {
			f.Detail = dialogDetail(since)
		}
		switch {
		case since != nil:
			f.Since = since.TS
			f.Operator = now.Sub(since.TS) >= th.WaitAfter
		case a.Session == "" && !a.Started.IsZero():
			f.Since = a.Started
			f.Operator = now.Sub(a.Started) >= th.WaitAfter
		}
		return append(out, f)
	}
	if !a.State.Running() {
		return nil
	}
	if len(mine) == 0 {
		return []Finding{{Agent: a.Name, Kind: HookSilent, Lead: lead, Operator: true,
			Detail: "alive, and no hook event in the spool: the session may sit at a trust dialog or run without skein's plugin"}}
	}
	if f, ok := stalled(a, mine, now, th); ok && !waitingIdle(a) {
		f.Lead = lead
		out = append(out, f)
	} else if f, ok := silent(a, mine, now, th); ok {
		f.Lead = lead
		out = append(out, f)
	}
	return out
}

// eventsOf is a's own of events: its session's where both name one, and
// those since its start where it has none.
func eventsOf(a Agent, events []spec.SpoolEvent) []spec.SpoolEvent {
	mine := events[:0:0]
	for _, e := range events {
		if e.Agent == a.Name && (a.Session == "" || e.Session == "" || e.Session == a.Session) &&
			(a.Session != "" || a.Started.IsZero() || !e.TS.Before(a.Started)) {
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
		// to background tasks.
		case spec.SpoolToolBefore, spec.SpoolToolAfter, spec.SpoolToolFailed, spec.SpoolMessageSent, spec.SpoolSubagentStart, spec.SpoolTurnEnd:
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

func lastOf(ev []spec.SpoolEvent, kind string) *spec.SpoolEvent {
	for i := len(ev) - 1; i >= 0; i-- {
		if ev[i].Kind == kind {
			return &ev[i]
		}
	}
	return nil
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

func orNote(s, def string) string {
	if s != "" {
		return s
	}
	return def
}

// Deps are what a round reaches: the clock, the operator's channel, the
// lead's inbox and the spool.
type Deps struct {
	Now      func() time.Time
	Notifier spec.Notifier
	// Dirs is skein's folders, which hold the leads' inboxes and the spool.
	Dirs paths.Dirs
	// Waits is the record a told wait is removed from.
	Waits  spec.WaitRecord
	Post   func(d paths.Dirs, project, agent string, n spec.InboxNote) error
	Record func(d paths.Dirs, e spec.SpoolEvent) error
}

// Delivering is d with the fleet's own delivery, as the build wired it: a
// finding's note posted to its lead's inbox (spec.WiredInbox), and its line
// appended to the spool and given to events as well (spec.SpoolAppend), nil
// events giving it none; each is refused by name where nothing is wired.
// This package imports neither store.
func Delivering(ctx context.Context, events spec.EngineEvents, d Deps) Deps {
	d.Post = func(dirs paths.Dirs, project, agent string, n spec.InboxNote) error {
		in, err := spec.WiredInbox()
		if err != nil {
			return err
		}
		return in.Post(dirs.State, project, agent, n)
	}
	d.Record = func(dirs paths.Dirs, e spec.SpoolEvent) error { return spec.SpoolAppend(ctx, dirs.State, events, e) }
	return d
}

// A Sent is one notice a round delivered, or failed to.
type Sent struct {
	Finding Finding `json:"finding"`
	To      string  `json:"to"` // the lead's name, or the notifier's
	Err     string  `json:"err,omitempty"`
}

// Logged is the To of a notice kept as a record and posted to no one: a
// note held asks nothing of its lead or its sender, since skein delivers it
// itself, so it is a line in the spool's record, which status and the
// morning report read, and never a hook message that forces a turn.
const Logged = "the record"

// tellAgents posts f to its lead and its senders not yet told, marking each
// that took it in done; a failed post is not marked. A held-note finding is
// posted to no one: it is recorded once, as Logged.
func tellAgents(project string, f Finding, done map[string]bool, again retries, d Deps, now time.Time) []Sent {
	if f.Kind == NoteHeld {
		if f.Lead == "" && len(f.Senders) == 0 || done[f.Key()+"|logged"] {
			return nil
		}
		done[f.Key()+"|logged"] = true
		return []Sent{{Finding: f, To: Logged}}
	}
	var out []Sent
	for _, to := range f.told() {
		mark := f.Key() + f.mark(to)
		if done[mark] || again.waiting(mark, now) {
			continue
		}
		s := Sent{Finding: f, To: to}
		then := ". skein tells you and acts on nothing: look, answer it, or take it up the ladder."
		if isCI(f.Kind) {
			then = ". skein tells you and acts on nothing: read the run and carry on."
		}
		n := spec.InboxNote{ID: spec.NewEventID(now), At: now, From: f.Agent, Text: f.Line(now) + then}
		if err := d.Post(d.Dirs, project, to, n); err != nil {
			s.Err = err.Error()
			again.fail(mark, now)
		} else {
			done[mark] = true
		}
		out = append(out, s)
	}
	return out
}

// endWait removes the wait f answers once every agent it is for has been
// told, and says in a Sent when the record could not be changed: the wait
// stays and is removed next round, f's marks keeping it from being told twice.
func endWait(ctx context.Context, project string, f Finding, done map[string]bool, d Deps) []Sent {
	if f.Wait == nil {
		return nil
	}
	for _, to := range f.told() {
		if !done[f.Key()+f.mark(to)] {
			return nil
		}
	}
	if err := d.Waits.RemoveWait(ctx, project, *f.Wait); err != nil {
		return []Sent{{Finding: f, To: "the record of waits", Err: err.Error()}}
	}
	return nil
}

// Round tells each finding's lead, and the operator where it says so, once
// per episode: notified.json in the project's state folder keeps which,
// for the findings still open. A
// failed send is not marked: a later round tries it again, after a wait that
// doubles with each failure (notify-retry.json).
func Round(ctx context.Context, project string, findings []Finding, d Deps) ([]Sent, error) {
	path, err := ledgerPath(d.Dirs, project)
	if err != nil {
		return nil, err
	}
	done := readLedger(path)
	again := readRetries(retriesPath(path))
	now := d.Now()
	var out []Sent
	for _, f := range findings {
		key := f.Key()
		out = append(out, tellAgents(project, f, done, again, d, now)...)
		out = append(out, endWait(ctx, project, f, done, d)...)
		if f.Operator && !done[key+"|operator"] && !again.waiting(key+"|operator", now) && d.Notifier != nil {
			s := Sent{Finding: f, To: d.Notifier.Name()}
			note := spec.Note{Title: project + ": " + f.Agent + " " + f.Kind, Body: f.Line(now), Priority: 4, Tags: []string{"skein", strings.ReplaceAll(f.Kind, " ", "-")}}
			if _, err := d.Notifier.Send(ctx, spec.Route{}, note, nil); err != nil {
				s.Err = err.Error()
				again.fail(key+"|operator", now)
			} else {
				done[key+"|operator"] = true
			}
			out = append(out, s)
		}
	}
	for _, s := range out {
		if d.Record != nil {
			_ = d.Record(d.Dirs, spec.SpoolEvent{TS: now, Project: project, Agent: s.Finding.Agent, Kind: spec.SpoolNotified, Src: "reconcile", //nolint:errcheck // a record of a notice; the ledger is the truth
				Data: map[string]any{"finding": s.Finding.Kind, "since": s.Finding.Since, "detail": s.Finding.Detail, "to": s.To, "err": s.Err}})
		}
	}
	// Only the findings still open are kept: an episode that closes and
	// opens again is a new one, and the ledger never grows past the fleet. A
	// lead's idle is the exception: its finding is gone while the lead takes a
	// turn, the notice's own among them, and the team's wait it told of may
	// still stand, so its marks stay until a new wait replaces them. A CI
	// run's marks stay for CIWindow: a round that reads no forge finds none.
	keep := map[string]bool{}
	idling := map[string]bool{}
	for _, f := range findings {
		if f.Kind == IdleLead {
			idling[f.Agent] = true
		}
	}
	for k := range done {
		if agent, rest, ok := strings.Cut(k, "|"); ok && strings.HasPrefix(rest, IdleLead+"|") && !idling[agent] || ciKept(k, now) {
			keep[k] = true
		}
	}
	for _, f := range findings {
		marks := []string{"|operator", "|logged"}
		for _, to := range f.told() {
			marks = append(marks, f.mark(to))
		}
		for _, m := range marks {
			if done[f.Key()+m] {
				keep[f.Key()+m] = true
			}
		}
	}
	if err := writeLedger(path, keep); err != nil {
		return out, err
	}
	again.open(findings)
	return out, writeRetries(retriesPath(path), again)
}

func ledgerPath(d paths.Dirs, project string) (string, error) {
	b, err := d.Binding(project, "x")
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(b))), "notified.json"), nil
}

func readLedger(path string) map[string]bool {
	m := map[string]bool{}
	readState(path, &m)
	return m
}

func writeLedger(path string, m map[string]bool) error { return writeState(path, m) }

// readState fills v from the JSON file at path, one of the watch's state
// files beside the ledger. A file that is missing or broken leaves v as it
// was: an empty ledger is a second push, never none, and an empty retry file
// an early retry.
func readState(path string, v any) {
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state folder
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, v) //nolint:errcheck // see above
}

func writeState(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return write.File(path, append(b, '\n'), write.Mode(0o600))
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

// HostFinding is the finding for a fault of the machine itself, from
// detail, the fault in words: told once to the operator, until it clears.
func HostFinding(detail string) Finding {
	return Finding{Agent: "host", Kind: HostFault, Operator: true, Detail: detail}
}
