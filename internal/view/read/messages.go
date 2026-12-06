package read

// Messages between sessions, rebuilt from both ends: SendMessage's to
// and text in the sender's transcript, the peer origin (or, failing it, the
// <cross-session-message> wrapper) in the receiver's. A message read at
// both ends is joined on the message id both name, and where one end has
// none, on its sender and its text, whitespace-normalised, within ten
// minutes.

import (
	"sort"
	"time"

	redactpkg "github.com/birdtable/skein/internal/kernel/redact"
)

// joinWindow is how far after a send an arrival still joins it: one more
// than this after a send is another message.
const joinWindow = 10 * time.Minute

type message struct {
	at         time.Time
	from, to   string // a declared agent's name, or the other end as it was written
	fromOut    bool   // the sender is outside the project
	toOut      bool
	text       text
	provenance string // sent, received or both
	delivered  *bool
	inferred   bool // an end is ours only by a session ref's name
}

type half struct {
	at   time.Time
	from string
	to   string
	text text
	key  string
	id   string
	ok   *bool
	used bool
}

// A text is a message's text, read when a route shows it: from the
// transcript again for one the index held only the place of, false when
// it can't be read.
type text func() (string, bool)

// join is every message of the project's agents, both halves matched where
// both were read, oldest first.
func (p *project) join() []message {
	sent, recv := p.halves()
	bySender := map[string][]*half{}
	byID := map[string]*half{}
	for _, s := range sent {
		bySender[s.from] = append(bySender[s.from], s)
		if s.id != "" {
			byID[s.id] = s
		}
	}
	var out []message
	for _, r := range recv {
		out = append(out, p.arrival(r, bySender, byID))
	}
	for _, s := range sent {
		if !s.used {
			out = append(out, p.unanswered(s))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out
}

// halves are every send and every arrival the agents' transcripts hold,
// the sends oldest first.
func (p *project) halves() (sent, recv []*half) {
	for _, ag := range p.agents {
		for _, f := range ag.files {
			for _, s := range f.Sent {
				sent = append(sent, &half{at: s.At, from: ag.a.Name, to: s.To, text: func() (string, bool) { return sentText(f, s) }, key: s.Key, id: s.MsgID, ok: s.OK})
			}
			for _, r := range f.Received {
				recv = append(recv, &half{at: r.At, from: r.From, to: ag.a.Name, text: func() (string, bool) { return receivedText(f, r) }, key: r.Key, id: r.MsgID})
			}
		}
	}
	sort.Slice(sent, func(i, j int) bool { return sent[i].at.Before(sent[j].at) })
	return sent, recv
}

// arrival is r, joined to its send: the one naming the same message id,
// or the first with the same sender and text, sent no more than
// joinWindow before it, to it.
func (p *project) arrival(r *half, bySender map[string][]*half, byID map[string]*half) message {
	yes := true
	m := message{at: r.at, to: r.to, text: r.text, provenance: "received", delivered: &yes}
	if s := byID[r.id]; r.id != "" && s != nil && !s.used {
		s.used = true
		m.at, m.from, m.provenance = s.at, s.from, "both"
		return m
	}
	from := p.roster(r.from)
	m.inferred = p.inferred(r.from)
	if from == "" {
		m.from, m.fromOut = outsideName(r.from), true
		return m
	}
	m.from = from
	for _, s := range bySender[from] {
		if !s.used && (s.id == "" || r.id == "") && s.key == r.key && s.at.Before(r.at.Add(time.Minute)) && r.at.Sub(s.at) <= joinWindow &&
			(p.roster(s.to) == "" || p.roster(s.to) == r.to) {
			s.used = true
			m.at, m.provenance = s.at, "both"
			m.inferred = m.inferred || p.inferred(s.to)
			break
		}
	}
	return m
}

// unanswered is a send no arrival matched. It was not delivered when the
// send failed, or when its receiver is one of ours, its transcripts read,
// and the window has passed with no arrival; otherwise nobody knows.
func (p *project) unanswered(s *half) message {
	no := false
	m := message{at: s.at, from: s.from, text: s.text, provenance: "sent"}
	if to := p.roster(s.to); to != "" {
		m.to, m.inferred = to, p.inferred(s.to)
	} else {
		m.to, m.toOut = outsideName(s.to), true
	}
	switch {
	case s.ok != nil && !*s.ok:
		m.delivered = &no
	case !m.toOut && p.byName[m.to].filesErr == nil && p.w.now.Sub(s.at) > joinWindow:
		m.delivered = &no
	}
	return m
}

func outsideName(s string) string {
	if s == "" {
		return "an unnamed session"
	}
	return s
}

// sideways is a message between two declared agents with no reporting line
// between them.
func (p *project) sideways(m message) bool {
	if m.fromOut || m.toOut {
		return false
	}
	a, b := p.byName[m.from], p.byName[m.to]
	if a == nil || b == nil {
		return false
	}
	return a.a.Parent() != b.a.Name && b.a.Parent() != a.a.Name
}

// redact is text with every secret's shape replaced by its rule id
// (internal/kernel/redact).
func redact(text string) string { return redactpkg.Shapes().String(text) }
