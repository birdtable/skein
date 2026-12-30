package report

// The night judged: what the first unattended night is held to, read from the
// records the report already reads. Dialogs says how many opened, how many
// were answered and how many stand open; Notes the notes and events held
// undelivered; PastLimit the starts a person lifted the account's limit for.
// Check is the verdict over the whole report. A section whose records could
// not be read says so and holds no count: unread, never 0 (R5).

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Check's exit codes: the night is clean, something stands open, or a
// record could not be read and the night can't be judged.
const (
	CheckClean  = 0
	CheckOpen   = 1
	CheckUnread = 4
)

// dialogWhy says whether an attention reason is a dialog a session waits at.
func dialogWhy(why string) bool {
	switch why {
	case "permission", "question", "elicitation":
		return true
	}
	return false
}

// progress says whether an event is one a session only writes once it went on
// past a dialog.
func progress(kind string) bool {
	switch kind {
	case spec.SpoolToolBefore, spec.SpoolToolAfter, spec.SpoolToolFailed,
		spec.SpoolTurnStart, spec.SpoolTurnEnd, spec.SpoolTurnError,
		spec.SpoolSubagentStart, spec.SpoolSubagentEnd:
		return true
	}
	return false
}

// DialogCount is one agent's dialogs over the span: opened, answered (the
// session went on after), and still open at the span's end.
type DialogCount struct {
	Agent    string `json:"agent"`
	Opened   int    `json:"opened"`
	Answered int    `json:"answered"`
	Open     int    `json:"open"`
}

// Dialogs are the dialogs sessions waited at. Unread says why they were not
// read, and then Agents is empty: no count stands for none.
type Dialogs struct {
	Agents []DialogCount `json:"agents"`
	Unread string        `json:"unread,omitempty"`
}

// HeldNotes are the notes waiting undelivered for one agent: how many, since
// when, and whether the oldest waited longer than [report] note_held_after.
type HeldNotes struct {
	Agent   string    `json:"agent"`
	Count   int       `json:"count"`
	Since   time.Time `json:"since"`
	Overdue bool      `json:"overdue"`
}

// UnsentEvents are the events of one agent's sessions that skein-engine has
// not taken in yet: the latest of them, and whether it is overdue.
type UnsentEvents struct {
	Agent   string    `json:"agent"`
	Latest  time.Time `json:"latest"`
	Overdue bool      `json:"overdue"`
}

// Notes are the notes and events held undelivered at the span's end. Unread
// says what could not be read, and a list that stands for what was not read
// is never a list of none.
type Notes struct {
	Held   []HeldNotes    `json:"held"`
	Unsent []UnsentEvents `json:"unsent"`
	Unread []string       `json:"unread,omitempty"`
}

// Held is one agent's inbox as it was read: what waits, or why it could not
// be read.
type Held struct {
	Agent  string
	Count  int
	Since  time.Time
	Unread string
}

// judged builds the three sections from in.
func (r *Report) judged(in Inputs) {
	r.dialogs(in)
	r.notes(in)
	r.pastLimit(in)
}

func (r *Report) dialogs(in Inputs) {
	r.Dialogs = Dialogs{Agents: []DialogCount{}}
	if in.EventsErr != "" || len(in.Events.Unread) > 0 || in.Events.Torn > 0 {
		r.Dialogs.Unread = "the events were not read whole"
		return
	}
	by := map[string]*DialogCount{}
	open := map[string]bool{}
	for _, e := range in.Events.Events {
		if e.Agent == "" {
			continue
		}
		c := by[e.Agent]
		if c == nil {
			c = &DialogCount{Agent: e.Agent}
			by[e.Agent] = c
		}
		switch {
		case e.Kind == spec.SpoolAttention && dialogWhy(e.Str("why")):
			if !open[e.Agent] {
				c.Opened++
				open[e.Agent] = true
			}
		case progress(e.Kind) && open[e.Agent]:
			c.Answered++
			open[e.Agent] = false
		}
	}
	for name, c := range by {
		if open[name] {
			c.Open = 1
		}
		if c.Opened > 0 {
			r.Dialogs.Agents = append(r.Dialogs.Agents, *c)
		}
	}
	slices.SortFunc(r.Dialogs.Agents, func(a, b DialogCount) int { return cmp.Compare(a.Agent, b.Agent) })
}

func (r *Report) notes(in Inputs) {
	r.Notes = Notes{Held: []HeldNotes{}, Unsent: []UnsentEvents{}}
	after := cmp.Or(in.NoteHeldAfter, roster.DefaultNoteHeldAfter)
	for _, h := range in.Held {
		if h.Unread != "" {
			r.Notes.Unread = append(r.Notes.Unread, h.Agent+"'s held notes: "+h.Unread)
			continue
		}
		if h.Count > 0 {
			r.Notes.Held = append(r.Notes.Held, HeldNotes{Agent: h.Agent, Count: h.Count, Since: h.Since, Overdue: in.Now.Sub(h.Since) > after})
		}
	}
	if in.UnsentErr != "" {
		r.Notes.Unread = append(r.Notes.Unread, "the events not yet taken in: "+in.UnsentErr)
	}
	for agent, at := range in.Unsent {
		r.Notes.Unsent = append(r.Notes.Unsent, UnsentEvents{Agent: agent, Latest: at, Overdue: in.Now.Sub(at) > after})
	}
	slices.SortFunc(r.Notes.Held, func(a, b HeldNotes) int { return cmp.Compare(a.Agent, b.Agent) })
	slices.SortFunc(r.Notes.Unsent, func(a, b UnsentEvents) int { return cmp.Compare(a.Agent, b.Agent) })
}

func (r *Report) pastLimit(in Inputs) {
	if in.LedgerErr != "" || !in.LedgerRead {
		return
	}
	n := 0
	for _, c := range in.PastLimit {
		n += c
	}
	r.PastLimitStarts = &n
}

// A Verdict is the night's check: its exit code and each reason for it.
type Verdict struct {
	Code    int      `json:"code"`
	Clean   bool     `json:"clean"`
	Reasons []string `json:"reasons"`
}

// Check judges r against the night's done-when: no agent stuck, no dialog
// unanswered, no limit or stall unhandled and no note lost. Anything unread
// is CheckUnread, whatever else stands open, since a night that could not be
// read whole can't be called clean; anything open is CheckOpen. nightMin is
// the shortest span that is a night, 0 for any.
func (r Report) Check(nightMin time.Duration) Verdict {
	var open, unread []string
	unread = append(unread, r.Unread...)
	if r.Dialogs.Unread != "" {
		unread = append(unread, "dialogs: "+r.Dialogs.Unread)
	}
	unread = append(unread, r.Notes.Unread...)
	if r.PastLimitStarts == nil {
		unread = append(unread, "starts past the limit: the history was not read")
	}
	if r.Numbers.Fleet.LimitsHit == nil {
		unread = append(unread, "limits hit: unread")
	}
	if span := r.Until.Sub(r.Since); nightMin > 0 && span < nightMin {
		open = append(open, fmt.Sprintf("the span is %s, shorter than a night of %s", minutes(span), minutes(nightMin)))
	}
	add := func(n int, what string) {
		if n > 0 {
			open = append(open, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(len(r.NeedsYou), "items need a person")
	add(len(r.Open), "questions stand open")
	add(r.openDialogs(), "dialogs stand unanswered")
	add(r.overdueNotes(), "notes or events held past their time")
	add(r.failedNotices(), "notices not delivered")
	add(r.unhandledStalls(), "stalls not answered by their lead")
	if stuck := r.liveStalls(); len(stuck) > 0 {
		open = append(open, fmt.Sprintf("%d agents still stuck: %s", len(stuck), strings.Join(stuck, ", ")))
	}
	add(r.heldStarts(), "starts still held in the queue")
	v := Verdict{Reasons: []string{}}
	switch {
	case len(unread) > 0:
		v.Code, v.Reasons = CheckUnread, append(unread, open...)
	case len(open) > 0:
		v.Code, v.Reasons = CheckOpen, open
	default:
		v.Clean = true
	}
	return v
}

func (r Report) openDialogs() (n int) {
	for _, d := range r.Dialogs.Agents {
		n += d.Open
	}
	return n
}

func (r Report) overdueNotes() (n int) {
	for _, h := range r.Notes.Held {
		if h.Overdue {
			n++
		}
	}
	for _, u := range r.Notes.Unsent {
		if u.Overdue {
			n++
		}
	}
	return n
}

func (r Report) failedNotices() (n int) {
	for _, t := range r.Told {
		n += t.Failed
	}
	return n
}

func (r Report) unhandledStalls() (n int) {
	for _, s := range r.StallNotices {
		n += max(s.Notices-s.Answered, 0)
	}
	return n
}

// liveStalls are the agents whose stall still stood at the span's end, each
// once, by name.
func (r Report) liveStalls() []string {
	var names []string
	for _, s := range r.Stalls {
		if strings.HasPrefix(s.What, "still ") && !slices.Contains(names, s.Agent) {
			names = append(names, s.Agent)
		}
	}
	slices.Sort(names)
	return names
}

func (r Report) heldStarts() (n int) {
	for _, w := range r.QueueWaits {
		if w.Admitted == nil {
			n++
		}
	}
	return n
}

// judgedSection is the night judged, in Markdown.
func judgedSection(b *strings.Builder, r Report, z zone) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Dialogs\n\n")
	switch {
	case r.Dialogs.Unread != "":
		p("Unread: %s.\n", r.Dialogs.Unread)
	case len(r.Dialogs.Agents) == 0:
		p("None opened.\n")
	}
	for _, d := range r.Dialogs.Agents {
		p("- %s: %d opened, %d answered, %d open\n", d.Agent, d.Opened, d.Answered, d.Open)
	}
	p("\n## Notes held\n\n")
	if len(r.Notes.Held)+len(r.Notes.Unsent)+len(r.Notes.Unread) == 0 {
		p("None.\n")
	}
	for _, h := range r.Notes.Held {
		p("- %s: %s waiting since %s%s\n", h.Agent, english.Plural(h.Count, "note", ""), z.stamp(h.Since), overdueWord(h.Overdue))
	}
	for _, u := range r.Notes.Unsent {
		p("- %s: events not yet taken in, the latest at %s%s\n", u.Agent, z.stamp(u.Latest), overdueWord(u.Overdue))
	}
	for _, u := range r.Notes.Unread {
		p("- unread: %s\n", u)
	}
	p("\nStarts past the limit: %s\n", count(r.PastLimitStarts))
}

func overdueWord(overdue bool) string {
	if overdue {
		return ", overdue"
	}
	return ""
}
