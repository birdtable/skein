package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/redact"
)

// CheckpointVersion is the checkpoint's own format: one written by another
// is not read, and the file is parsed again from its start.
const CheckpointVersion = 6

// A checkpoint is what a Parser needs to go on but the line it is part way
// through and what the index's rows hold of the file: with
// the rows, a parser resumed from it reads on from where this one stopped
// and says what this one would have said. All of it is held to
// fact.StateMax.
type checkpoint struct {
	Version int
	C       continuation
}

// continuation is rule 12's state: no step, message or minute, which are
// rows. It holds no message text, and what it keeps of a line, a folder or
// a model, is redacted.
type continuation struct {
	Seen   [8]reply
	SeenAt int
	MsgIDs []string
	Skip   bool
	Moved  time.Time
	Turn   string
	E      *emitState `json:",omitempty"`
	// the File's own, which no row holds
	SessionID, Cwd, Model string
	First, Last           time.Time
	Lines, Torn, Long     int
	Dropped               int
	Mode                  string
	ModeAt                time.Time
	LastText              textRef
	Open                  []openCall
}

// A textRef is where a text is in the transcript: its line's span, and the
// text's Key.
type textRef struct {
	At, N int64
	Key   string `json:",omitempty"`
}

// An openCall is a tool call waiting for its result, which the rows find
// by its id: its step, its send, its background.
type openCall struct {
	ID  string
	At  time.Time
	MCP *savedKey `json:",omitempty"`
}

type savedKey struct {
	Hour         int64
	Server, Tool string
}

// Checkpoint is the parser's state and the file offset a resumed parser
// reads on from: the start of a line it has not read whole, so a line
// still being written is read once, when it is done. Inside a line past
// MaxLine, it is where the parser stopped, and the rest is skipped. A
// state over fact.StateMax is fact.ErrState: the file is parsed again from
// its start (rule 12).
func (p *Parser) Checkpoint() ([]byte, int64, error) {
	f := &p.f
	c := continuation{Seen: p.seen, SeenAt: p.seenAt, MsgIDs: p.msgRing, Skip: p.skip, Moved: p.moved, Turn: p.turnID,
		SessionID: f.SessionID, Cwd: redact.Shapes().String(f.Cwd), Model: redact.Shapes().String(f.Model), First: f.First, Last: f.Last,
		Lines: f.Lines, Torn: f.Torn, Long: f.Long, Dropped: f.Dropped, Mode: f.Mode, ModeAt: f.ModeAt,
		LastText: textRef{At: f.LastSrc.At, N: f.LastSrc.N, Key: keyOf(f.LastText)}}
	if p.e != nil {
		e := p.e.s
		e.Sum, e.HeadLen, e.HeadSum = p.e.saved()
		c.E = &e
	}
	for _, id := range p.opened {
		q := p.pending[id]
		o := openCall{ID: id, At: q.at}
		if q.mcp != nil {
			o.MCP = &savedKey{q.mcp.hour, q.mcp.server, q.mcp.tool}
		}
		c.Open = append(c.Open, o)
	}
	b, err := json.Marshal(checkpoint{Version: CheckpointVersion, C: c})
	if err != nil {
		return nil, 0, err
	}
	if len(b) > fact.StateMax {
		return nil, 0, fmt.Errorf("%w: the parser's state is %d bytes", fact.ErrState, len(b))
	}
	return b, p.resumeAt(), nil
}

// resumeAt is where a parser resumed from p's state reads on.
func (p *Parser) resumeAt() int64 {
	if len(p.carry) > 0 && !p.skip {
		return p.lineAt
	}
	return p.fed
}

// Resume is a parser for the transcript at path, in the state a checkpoint
// holds and with what the index's rows hold of the file before offset, the
// offset Checkpoint gave, to be fed from there. r is the transcript, from
// which the last reply's text is read again: a line that no longer gives
// it is an error, and the file is read from its start.
func Resume(r io.ReaderAt, path string, state []byte, offset int64, past fact.Past) (*Parser, error) {
	var k checkpoint
	if err := json.Unmarshal(state, &k); err != nil {
		return nil, err
	}
	if k.Version != CheckpointVersion {
		return nil, errors.New("a checkpoint of another version")
	}
	c := k.C
	if err := check(&c); err != nil {
		return nil, err
	}
	p := NewParser(path)
	f := &p.f
	f.SessionID, f.Cwd, f.Model, f.First, f.Last = c.SessionID, c.Cwd, c.Model, c.First, c.Last
	f.Lines, f.Torn, f.Long, f.Dropped, f.Mode, f.ModeAt = c.Lines, c.Torn, c.Long, c.Dropped, c.Mode, c.ModeAt
	f.LastSrc = span{At: c.LastText.At, N: c.LastText.N}
	if c.LastText.Key != "" {
		t, ok := readText(r, f.LastSrc, c.LastText.Key, func(g *File) []string { return []string{g.LastText} })
		if !ok {
			return nil, errors.New("a transcript that no longer holds the reply its checkpoint names")
		}
		f.LastText = t
	}
	p.past(past)
	for _, o := range c.Open {
		q := pend{step: -1, sent: -1, bg: -1, at: o.At}
		if m := o.MCP; m != nil {
			if k := (mcpKey{m.Hour, m.Server, m.Tool}); p.mcp[k] != nil {
				q.mcp = &k
			}
		}
		for i := len(f.Steps) - 1; i >= 0; i-- {
			if f.Steps[i].ID == o.ID {
				q.step = i
				break
			}
		}
		for i := len(f.Sent) - 1; i >= 0; i-- {
			if f.Sent[i].Use == o.ID {
				q.sent = i
				break
			}
		}
		for i := len(f.Background) - 1; i >= 0; i-- {
			if f.Background[i].Use == o.ID {
				q.bg = i
				break
			}
		}
		p.open(o.ID, q)
	}
	for _, id := range c.MsgIDs {
		p.msgIDs[id] = true
	}
	p.msgRing = c.MsgIDs
	e, err := carried(r, c.E, offset)
	if err != nil {
		return nil, err
	}
	p.e = e
	p.seen, p.seenAt, p.skip, p.moved, p.turnID = c.Seen, c.SeenAt, c.Skip, c.Moved, c.Turn
	p.fed, p.lineAt = offset, offset
	return p, nil
}

// past is the File of what the index's rows hold of the file, as a parser
// that read it would hold it.
func (p *Parser) past(r fact.Past) {
	f := &p.f
	for _, m := range r.Minutes {
		f.Minutes[m.At.Unix()/60] = &Minute{Turns: m.Turns, Replies: m.Replies, Tools: m.Tools, Errors: m.Errors,
			Tokens: Tokens{Input: m.In, Output: m.Out, CacheRead: m.CacheRead, CacheWrite: m.CacheWrite}, Context: m.Context, HasContext: m.HasContext}
	}
	for _, a := range r.Steps {
		s := Step{ID: a.ID, At: a.At, Tool: a.Tool, Target: a.Target, OK: a.OK}
		if a.OK != nil {
			ms := a.EndedAt.Sub(a.At).Milliseconds()
			s.Millis = &ms
		}
		f.Steps = append(f.Steps, s)
	}
	for _, m := range r.Sent {
		f.Sent = append(f.Sent, Sent{At: m.At, To: m.ToName, Key: m.TextSum, Summary: m.Summary, OK: m.OK, MsgID: m.MsgID,
			Src: span{At: m.Offset, N: m.LineBytes}, Use: m.Action})
	}
	for _, m := range r.Received {
		f.Received = append(f.Received, Received{At: m.At, From: m.From, Key: m.TextSum, MsgID: m.MsgID, Src: span{At: m.Offset, N: m.LineBytes}})
	}
	f.Compactions = append(f.Compactions, r.Compactions...)
	f.Starts = append(f.Starts, r.Starts...)
	for _, h := range r.MCP {
		server, tool, ok := MCPName(h.Tool)
		if !ok {
			continue
		}
		k := mcpKey{h.Hour.Unix(), server, tool}
		p.mcp[k] = &MCPCall{Hour: h.Hour, Server: server, Tool: tool, Calls: h.Calls, Errors: h.Errors, Last: h.Last}
	}
	for _, b := range r.Backgrounds {
		g := Background{ID: b.Task, Kind: b.Kind, What: b.What, Start: b.At, Status: b.Status, Tokens: b.Tokens, Async: b.Async,
			Use: b.Action, Sess: b.Session, Off: b.Offset}
		if !b.EndedAt.IsZero() {
			end := b.EndedAt
			g.End = &end
		}
		if b.Task != "" {
			p.bgByID[b.Task] = len(f.Background)
		}
		f.Background = append(f.Background, g)
	}
}

// check is whether a checkpoint is one a Parser could have written: one a
// torn or foreign file filled is read from the transcript's start, never
// let near a slice.
func check(c *continuation) error {
	bad := errors.New("a checkpoint no parser wrote")
	if c.SeenAt < 0 || len(c.MsgIDs) > recentMsgs || len(c.Open) > MaxOpen {
		return bad
	}
	if e := c.E; e != nil && (len(e.Calls) > recentCalls || len(e.Open) > MaxOpen || len(e.Sessions) > maxSessions) {
		return bad
	}
	if r := c.LastText; r.At < 0 || r.N < 0 || r.N > MaxLine+1 {
		return bad
	}
	return nil
}

// SentText is s's text: as read, or for a send a resumed parser holds only
// the place of, read from its line in the transcript again. It is false
// when the line no longer gives a text of s's Key: unread, never "".
func SentText(f *File, s Sent) (string, bool) {
	if s.Text != "" || s.Key == "" {
		return s.Text, true
	}
	return lineText(f, s.Src, s.Key, func(g *File) (out []string) {
		for _, m := range g.Sent {
			out = append(out, m.Text)
		}
		return out
	})
}

// ReceivedText is r's text, as SentText is a send's.
func ReceivedText(f *File, r Received) (string, bool) {
	if r.Text != "" || r.Key == "" {
		return r.Text, true
	}
	return lineText(f, r.Src, r.Key, func(g *File) (out []string) {
		for _, m := range g.Received {
			out = append(out, m.Text)
		}
		return out
	})
}

func lineText(f *File, s span, key string, of func(*File) []string) (string, bool) {
	fh, err := os.Open(f.Path)
	if err != nil {
		return "", false
	}
	defer func() { _ = fh.Close() }()
	return readText(fh, s, key, of)
}

// readText is the text of key that the line at s gives, parsed alone.
func readText(r io.ReaderAt, s span, key string, of func(*File) []string) (string, bool) {
	if s.At < 0 || s.N <= 0 || s.N > MaxLine+1 {
		return "", false
	}
	b := make([]byte, s.N, s.N+1)
	if n, err := r.ReadAt(b, s.At); int64(n) < s.N && err != nil {
		return "", false
	}
	q := NewParser("")
	_ = q.Feed(bytes.NewReader(append(b, '\n'))) //nolint:errcheck // a bytes.Reader does not fail
	for _, t := range of(&q.f) {
		if keyOf(t) == key {
			return t, true
		}
	}
	return "", false
}
