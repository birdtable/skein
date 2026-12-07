// Package ledger is skein's ledger: one line for every action skein takes
// or refuses, with its reason, so a night can be read back in the morning.
// It is kept in the Book the program wires, skein-engine's, and is never
// the project's run log of NOW lines.
//
// The first "queued" line for an agent is when it first queued: the
// admission queue's first-in-first-out survives a restart of skein.
package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Schema is the shape of a line Append writes. A field removed or retyped
// raises it. Schema 2 added the machine, the sequence, the run, the class,
// the region, the tenant and the three chain fields;
// every one is optional, so a schema 1 line is a schema 2 line with them
// empty.
const Schema = 2

// Readable is whether a line of schema is one this build reads: 1 or 2.
func Readable(schema int) bool { return schema == 1 || schema == Schema }

// ClassFull is the class a line with none is (12.2: class defaults to
// full).
const ClassFull = "full"

// A Line is one action.
type Line struct {
	Schema  int       `json:"schema"`
	At      time.Time `json:"at"`
	Project string    `json:"project"`
	Agent   string    `json:"agent,omitempty"`
	Action  string    `json:"action"`
	Reason  string    `json:"reason"`
	// By is who asked: SKEIN_AGENT of the caller, or operator.
	By string `json:"by,omitempty"`
	// Config is the effective config's hash a start recorded.
	Config string `json:"config,omitempty"`
	// Exit is the status a close of a dead pane found its process ended
	// with, where the launcher kept it: nil is unread, never 0. A
	// close of an agent that stood down has none.
	Exit *int `json:"exit,omitempty"`
	// Session is the runtime's session a start ran or a resume picked up, as
	// skein minted or bound it; "" on any other line.
	Session string `json:"session,omitempty"`
	// Ticket is the issue a run's task or a note named, owner/repo#123,
	// from the first issue or pull request url in it (TicketOf): what the
	// dispatch skill sends.
	Ticket string `json:"ticket,omitempty"`
	// Minutes is how long a note was held while its agent was focused on,
	// on the line that releases it.
	Minutes int `json:"minutes,omitempty"`
	// Fresh is a queue line for a start asked for with --fresh: the
	// start that runs it, a watch's or a later up's, starts it fresh. A line
	// without it, as every line written before --fresh was, is a resume's.
	Fresh bool `json:"fresh,omitempty"`
	// PastLimit is a start line for a start --past-limit let past a full
	// account.
	PastLimit bool `json:"past_limit,omitempty"`
	// Account is a queue line for a start asked for with --account:
	// a label or auto, which the start that runs it keeps. A line without it
	// leaves the account to the roster.
	Account string `json:"account,omitempty"`
	// HookNeeds is a start line's programs its repo's git hooks need and the
	// agent's PATH lacks, sorted, one ", " between them (WithHookNeeds): the
	// agent started knowing a push of its would fail (#415). "" on any other
	// line, and on a start whose hooks all run.
	HookNeeds string `json:"hook_needs,omitempty"`
	// Take is a JobTaken line's hold of a job's slot (TakeLine).
	Take *Take `json:"take,omitempty"`

	// Schema 2 (12.2, ledger): the line's place on its machine's chain.
	// Each is empty on a schema 1 line, and left out when empty.

	// Machine and Seq are the line's key: which machine wrote it, and its
	// place in that machine's ledger.
	Machine string `json:"machine,omitempty"`
	Seq     int64  `json:"seq,omitempty"`
	RunID   string `json:"run_id,omitempty"`
	// Class is how much of the line may be kept; "" is ClassFull.
	Class  string `json:"class,omitempty"`
	Region string `json:"region,omitempty"`
	Tenant string `json:"tenant,omitempty"`
	// PayloadDigest, PrevHash and Hash are the chain, each lowercase hex:
	// the digest of the line as written, the hash of the line before it,
	// and sha256(prev_hash || payload_digest).
	PayloadDigest string `json:"payload_digest,omitempty"`
	PrevHash      string `json:"prev_hash,omitempty"`
	Hash          string `json:"hash,omitempty"`

	// keys are the line's keys in the order it was read, each a key Line
	// knows (raw nil) or one it does not, with its value as written: a key
	// a later skein adds survives a read and a write, in its place, so a
	// verifier can hash the whole object.
	keys []key
}

// A key is one key of a line as it was read.
type key struct {
	name string
	raw  json.RawMessage // nil for a key Line has a field for
}

// fields is Line without its methods: its fields as encoding/json writes
// and reads them.
type fields Line

// known is the keys Line has a field for, from its json tags.
var known = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	t := reflect.TypeFor[fields]()
	for i := range t.NumField() {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			m[name] = true
		}
	}
	return m
})

// hexLower is lowercase hex, a chain field's form.
var hexLower = regexp.MustCompile(`^[0-9a-f]+$`)

// UnmarshalJSON reads a line, keeping the order of its keys and the value
// of every key Line has no field for. A chain field that is not lowercase
// hex is refused.
func (l *Line) UnmarshalJSON(b []byte) error {
	var f fields
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	pairs, err := object(b)
	if err != nil {
		return err
	}
	for _, h := range []struct{ name, v string }{{"payload_digest", f.PayloadDigest}, {"prev_hash", f.PrevHash}, {"hash", f.Hash}} {
		if h.v != "" && !hexLower.MatchString(h.v) {
			return fmt.Errorf("a ledger line's %s is not lowercase hex", h.name)
		}
	}
	f.keys = make([]key, 0, len(pairs))
	for _, p := range pairs {
		if known()[p.name] {
			p.raw = nil
		}
		f.keys = append(f.keys, p)
	}
	*l = Line(f)
	return nil
}

// MarshalJSON writes a line. One that was read is written in its keys'
// order, each key it did not know as it was; a key it knows that is now
// empty is left out, and one set since is written after them, in Line's
// order, so a line Append wrote, read and written again, is the line as
// it was. One never read is Line's fields, in order.
func (l Line) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(fields(l))
	if err != nil || l.keys == nil {
		return b, err
	}
	ours, err := object(b)
	if err != nil {
		return nil, err
	}
	val := make(map[string]json.RawMessage, len(ours))
	for _, p := range ours {
		val[p.name] = p.raw
	}
	var out bytes.Buffer
	written := map[string]bool{}
	put := func(name string, raw json.RawMessage) {
		if written[name] {
			return
		}
		written[name] = true
		if out.Len() > 0 {
			out.WriteByte(',')
		}
		k, _ := json.Marshal(name) //nolint:errcheck // a string always marshals
		out.Write(k)
		out.WriteByte(':')
		out.Write(raw)
	}
	for _, k := range l.keys {
		switch {
		case k.raw != nil:
			put(k.name, k.raw)
		case val[k.name] != nil:
			put(k.name, val[k.name])
		}
	}
	for _, p := range ours {
		put(p.name, p.raw)
	}
	return append(append([]byte{'{'}, out.Bytes()...), '}'), nil
}

// object is a JSON object's keys and values, in order.
func object(b []byte) ([]key, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("a ledger line is not a JSON object")
	}
	var pairs []key
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return nil, err
		}
		name, _ := t.(string)
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, err
		}
		pairs = append(pairs, key{name: name, raw: raw})
	}
	return pairs, nil
}

// DropLine is the line for a held note taken out of agent's inbox
// unread: who sent it, which note and why, so a drop is never silent.
func DropLine(at time.Time, project, agent, id, from, ticket, why, by string) Line {
	return Line{At: at, Project: project, Agent: agent, Action: Dropped, By: by, Ticket: ticket,
		Reason: fmt.Sprintf("the note %s from %s was dropped unread: %s", id, from, why)}
}

// ticketURL is a GitHub issue's or pull request's url.
var ticketURL = regexp.MustCompile(`https://github\.com/([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9._-]+)/(?:issues|pull)/([1-9][0-9]{0,9})\b`)

// TicketOf is the ticket the first issue or pull request url in text
// names, owner/repo#123, or "" when it holds none. A note that only
// mentions #123 names no repo, and so no ticket: never guessed.
func TicketOf(text string) string {
	m := ticketURL.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2] + "#" + m[3]
}

// TicketRef is the ticket s names, owner/repo#123, whether s is its url or
// already that form, and false for anything else.
func TicketRef(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if m := ticketShort.FindStringSubmatch(s); m != nil {
		return s, true
	}
	if m := ticketURL.FindStringSubmatch(s); m != nil && ticketURL.FindString(s) == s {
		return m[1] + "/" + m[2] + "#" + m[3], true
	}
	return "", false
}

// ticketShort is owner/repo#123.
var ticketShort = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9._-]+)#([1-9][0-9]{0,9})$`)
