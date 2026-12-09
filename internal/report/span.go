package report

// Every session of the span, from the Engine's rows (#407, B-606): an
// agent restarted N times is N+1 sessions, each summed and counted, and the
// messages each sent read for E2E's verdicts; and the wakes (#2989, G-534),
// so what holding notes for one wake saves is measured.

import (
	"fmt"
	"strings"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Span is one agent's sessions, notes and wakes over the report's span.
// SessionsUnread are the sessions whose messages could not be read for
// verdicts, each named under unread. A wake is a session started in the
// span whose first prompt was notes held for it; Notes are every note
// delivered to the agent in the span.
type Span struct {
	Agent          string `json:"agent"`
	Sessions       int    `json:"sessions"`
	SessionsUnread int    `json:"sessionsUnread,omitempty"`
	Notes          int64  `json:"notes"`
	Wakes          int    `json:"wakes"`
}

// Wakes are the roster's: its notes, its wakes, and the wakes saved against
// one wake per note.
type Wakes struct {
	Notes int64 `json:"notes"`
	Wakes int   `json:"wakes"`
	Saved int64 `json:"saved"`
}

// spans are each roster agent's Span and the roster's Wakes, or, where the
// Engine's rows were not read, why: never a night of no sessions.
func (r *Report) spans(in Inputs) {
	if in.SpansErr != "" {
		r.Unread = append(r.Unread, "sessions, tokens and wakes: the Engine's rows were not read: "+in.SpansErr)
		return
	}
	w := Wakes{}
	for _, a := range in.Agents {
		sp := in.Spans[a.Name]
		s := Span{Agent: a.Name, Sessions: len(sp.Sessions), Notes: sp.Notes}
		for _, x := range sp.Sessions {
			if x.Woke {
				s.Wakes++
			}
			if x.SentUnread != "" {
				s.SessionsUnread++
			}
		}
		if sp.Unread > 0 {
			r.Unread = append(r.Unread, fmt.Sprintf("%s of %s with a token count unread, not counted", english.Plural(int(sp.Unread), "call", ""), a.Name))
		}
		w.Notes += s.Notes
		w.Wakes += s.Wakes
		r.Spans = append(r.Spans, s)
	}
	w.Saved = w.Notes - int64(w.Wakes)
	r.Wakes = &w
}

// sentVerdicts are the verdicts in the messages each roster agent's sessions
// sent in the span, at the time each was sent. A session whose messages
// could not be read is named, so a verdict in it is said unseen.
func (r *Report) sentVerdicts(read spec.VerdictReader, in Inputs) []spec.Verdict {
	var msgs []spec.Verdict
	for _, a := range in.Agents {
		for _, s := range in.Spans[a.Name].Sessions {
			if s.SentUnread != "" {
				r.Unread = append(r.Unread, fmt.Sprintf("session %s of %s: its messages were not read for verdicts: %s", s.ID, a.Name, s.SentUnread))
			}
			for _, m := range s.Sent {
				if m.At.Before(in.Since) || m.At.After(in.Now) {
					continue
				}
				for _, v := range r.verdicts(read, m.Text, "a message from "+a.Name+" to "+m.To) {
					v.At = m.At
					msgs = append(msgs, v)
				}
			}
		}
	}
	return msgs
}

// spanSection is the sessions and wakes per agent, and the roster's wakes
// saved.
func spanSection(b *strings.Builder, r Report) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Sessions and wakes per agent\n\n")
	if r.Wakes == nil {
		p("Not read: the Engine's rows were not read.\n")
		return
	}
	p("| agent | sessions | notes | wakes | notes per wake |\n|---|---|---|---|---|\n")
	for _, s := range r.Spans {
		sessions := fmt.Sprint(s.Sessions)
		if s.SessionsUnread > 0 {
			sessions += fmt.Sprintf(" (%d unread)", s.SessionsUnread)
		}
		p("| %s | %s | %d | %d | %s |\n", s.Agent, sessions, s.Notes, s.Wakes, perWake(s.Notes, s.Wakes))
	}
	p("\n%s woke %s: %s saved against one wake per note.\n", english.Plural(int(r.Wakes.Notes), "note", ""),
		english.Plural(r.Wakes.Wakes, "time", "times"), english.Plural(int(r.Wakes.Saved), "wake", ""))
}

// perWake is notes over wakes to one place, "-" with no wake.
func perWake(notes int64, wakes int) string {
	if wakes == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f", float64(notes)/float64(wakes))
}
