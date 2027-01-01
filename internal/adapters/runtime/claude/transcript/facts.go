package transcript

import (
	"bytes"
	"crypto/sha256"
	"encoding"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/redact"
)

// The facts a parser emits are the index's: one value per
// thing a line said, keyed by where it came from, so a line read twice
// writes nothing new. They hold no text Claude wrote: counts, times, ids,
// names, and a target through redact.

// The emitter's bounds, each part of the continuation state.
const (
	// recentCalls is how many calls a later line of the same message may
	// still name: Claude writes a line per content block, one after another.
	recentCalls = 64
	// MaxOpen is how many tool calls wait for their result at once. Past
	// it the oldest is let go, and its result, if it ever comes, is not
	// joined to it.
	MaxOpen = 128
	// maxSessions is how many sessions one file names: a main session, or
	// a subagent and its parent.
	maxSessions = 64
	// maxID is the longest id kept: Claude's are 20 to 60 bytes.
	maxID = 128
)

// emitter is the part of a parser that emits facts, on only when a store
// keeps them: a parser that feeds the view alone does not digest every
// tool's input.
type emitter struct {
	out   fact.Facts
	queue map[string]int // a call in out.Calls by id, until Facts drains it
	s     emitState
	// sum is the sha256 of the file's bytes before where a resumed parser
	// reads on, nil while unread; head is its first fact.HeadMax of
	// them, which a resume finds again at the file's start.
	sum  hash.Hash
	head []byte
}

// emitState is what an emitter carries across a checkpoint. A call and an
// action it holds keep only their keys and what a later line changes: the
// statement that writes one again changes nothing else (sql.go).
type emitState struct {
	At       time.Time     // the newest line's time: a cost-state line has none
	Sessions []string      // those whose Session fact went out
	Prompt   string        // the main thread's prompt now
	Calls    []recentCall  // the newest calls, oldest first
	Open     []fact.Action // tool calls with no result yet, oldest first
	// Sum is the sha256's own state over the bytes before the checkpoint's
	// offset, HeadLen and HeadSum the length and digest of the first of
	// them: the digest goes on from it with no read of what came before.
	// None is a digest unread, as a checkpoint written before it has.
	Sum     []byte `json:",omitempty"`
	HeadLen int    `json:",omitempty"`
	HeadSum []byte `json:",omitempty"`
}

// A recentCall is what the state holds of a call, which a later line of its message may raise. Its
// fields go by fact.Call's names, as every checkpoint of this version spells them.
type recentCall struct {
	ID, Session                string
	Seq                        int64
	At                         time.Time
	Model, StopReason          string
	Out, Thinking, WebSearches int64
	Offset                     int64
}

// kept is c as the state holds it.
func kept(c fact.Call) recentCall {
	return recentCall{ID: c.ID, Session: c.Session, Seq: c.Seq, At: c.At, Model: c.Model, StopReason: c.StopReason,
		Out: c.Out, Thinking: c.Thinking, WebSearches: c.WebSearches, Offset: c.Offset}
}

// call is k as a fact, with what the call's first line alone says left empty.
func (k recentCall) call() fact.Call {
	return fact.Call{ID: k.ID, Session: k.Session, Seq: k.Seq, At: k.At, Model: k.Model, StopReason: k.StopReason,
		Out: k.Out, Thinking: k.Thinking, WebSearches: k.WebSearches, Offset: k.Offset}
}

// Emit turns the parser's facts on: Facts gives what it read since. The
// digest starts with them, from the file's first byte: a parser that read
// some before it has its digest unread.
func (p *Parser) Emit() {
	if p.e == nil {
		p.e = &emitter{queue: map[string]int{}}
		if p.resumeAt() == 0 {
			p.e.sum = sha256.New()
		}
	}
}

// Digest is the sha256 of the transcript's bytes the parser has read up to
// where a parser resumed from its checkpoint reads on: the same digest a
// parser that read them whole gives, kept from one checkpoint to the next
// with no read again of the file. It is nil while unread: a
// parser that emits no facts, or one resumed from a checkpoint that holds
// no digest or a broken one, never the digest of no bytes.
func (p *Parser) Digest() []byte {
	if p.e == nil || p.e.sum == nil {
		return nil
	}
	return p.e.sum.Sum(nil)
}

// feed is take, and the digest of what it read: each byte before where a
// resumed parser reads on, once. A line not yet read whole is digested
// when it is, since a resumed parser reads it again.
func (p *Parser) feed(chunk []byte) {
	held, from := p.carry, p.resumeAt()
	p.take(chunk)
	if p.e == nil || p.e.sum == nil {
		return
	}
	n := p.resumeAt() - from
	for _, b := range [][]byte{held, chunk} {
		k := min(n, int64(len(b)))
		p.e.digest(b[:k])
		n -= k
	}
}

// digest adds b to the sum, and to the head while it is short.
func (e *emitter) digest(b []byte) {
	_, _ = e.sum.Write(b) // a hash's Write does not fail
	if len(e.head) < fact.HeadMax {
		e.head = append(e.head, b[:min(len(b), fact.HeadMax-len(e.head))]...)
	}
}

// saved is the digest as a checkpoint carries it: none while unread.
func (e *emitter) saved() (sum []byte, headLen int, headSum []byte) {
	if e.sum == nil {
		return nil, 0, nil
	}
	m, ok := e.sum.(encoding.BinaryMarshaler)
	if !ok {
		return nil, 0, nil
	}
	if sum, _ = m.MarshalBinary(); sum == nil { // a sha256's state always marshals
		return nil, 0, nil
	}
	h := sha256.Sum256(e.head)
	return sum, len(e.head), h[:]
}

// errRewritten is a transcript whose start is not the one its checkpoint
// digested: written again in place, it is read from its start, and the
// digest with it.
var errRewritten = errors.New("a transcript rewritten since its checkpoint: its head differs")

// carried is the emitter a checkpoint's state s gives a parser resumed at
// offset in r, with the digest s carries, and none for no state: a parser
// that emitted no facts. A head that r no longer starts with is
// errRewritten. A digest s does not hold, or holds broken, short, or of
// another length than offset, is unread, and the checkpoint still loads.
func carried(r io.ReaderAt, s *emitState, offset int64) (*emitter, error) {
	if s == nil {
		return nil, nil
	}
	e := &emitter{queue: map[string]int{}, s: *s}
	state, n, sum := s.Sum, s.HeadLen, s.HeadSum
	e.s.Sum, e.s.HeadLen, e.s.HeadSum = nil, 0, nil
	h, ok := sha256.New().(interface {
		hash.Hash
		encoding.BinaryUnmarshaler
	})
	if !ok || len(sum) != sha256.Size || int64(n) != min(offset, fact.HeadMax) {
		return e, nil
	}
	head := make([]byte, n)
	if got, _ := r.ReadAt(head, 0); got < n || sha256.Sum256(head) != [sha256.Size]byte(sum) {
		return nil, errRewritten
	}
	// the state's last 8 bytes are how many bytes it digested, big-endian
	if len(state) < 8 || binary.BigEndian.Uint64(state[len(state)-8:]) != uint64(offset) { //nolint:gosec // offset is never negative
		return e, nil
	}
	if h.UnmarshalBinary(state) == nil {
		e.sum, e.head = h, head
	}
	return e, nil
}

// Emitting is whether the parser emits facts.
func (p *Parser) Emitting() bool { return p.e != nil }

// Facts are the facts read since the last call, and nothing when the
// parser does not emit them.
func (p *Parser) Facts() fact.Facts {
	if p.e == nil {
		return fact.Facts{}
	}
	f := p.e.out
	p.e.out, p.e.queue = fact.Facts{}, map[string]int{}
	return f
}

// The line fields only the facts read.
type factLine struct {
	AgentID        string          `json:"agentId"`
	TurnOrigin     json.RawMessage `json:"turnOrigin"`
	GitBranch      string          `json:"gitBranch"`
	RequestedModel string          `json:"requestedModel"`
	Effort         json.RawMessage `json:"effort"`
	Error          json.RawMessage `json:"error"`
	APIError       json.RawMessage `json:"apiError"`
	APIErrorStatus int             `json:"apiErrorStatus"`
	IsAPIError     bool            `json:"isApiErrorMessage"`
	// a compact_boundary line's
	Compact *struct {
		Trigger string `json:"trigger"`
		Pre     *int64 `json:"preTokens"`
		Post    *int64 `json:"postTokens"`
		Dropped *int64 `json:"cumulativeDroppedTokens"`
	} `json:"compactMetadata"`
	// a pr-link line's
	PRRepo   string `json:"prRepository"`
	PRNumber int64  `json:"prNumber"`
}

// costState is Claude's cost-state line: its totals for the process that
// wrote it, by Claude's own model label.
type costState struct {
	SessionID  string   `json:"sessionId"`
	Added      *int64   `json:"totalLinesAdded"`
	Removed    *int64   `json:"totalLinesRemoved"`
	API        *float64 `json:"totalAPIDuration"`
	APINoRetry *float64 `json:"totalAPIDurationWithoutRetries"`
	Tool       *float64 `json:"totalToolDuration"`
	Models     map[string]struct {
		In         int64    `json:"inputTokens"`
		Out        int64    `json:"outputTokens"`
		Thinking   int64    `json:"thinkingTokens"`
		CacheRead  int64    `json:"cacheReadInputTokens"`
		CacheWrite int64    `json:"cacheCreationInputTokens"`
		Web        int64    `json:"webSearchRequests"`
		Cost       *float64 `json:"costUSD"`
	} `json:"modelUsage"`
}

// inRange is whether at can be a fact's time: the index holds times from
// 2001 to 5138, and a line outside them would fail its source for good.
func inRange(at time.Time) bool {
	ms := at.UnixMilli()
	return ms >= 1e12 && ms <= 1e14
}

// session is the session a line belongs to: a subagent's own id, or the
// file's. Its Session fact goes out with the first line that names it.
func (e *emitter) session(l line, fl *factLine, at time.Time) string {
	id, parent := cut(l.SessionID, maxID), ""
	if fl.AgentID != "" {
		id, parent = cut(fl.AgentID, maxID), id
	}
	if id == "" || !inRange(at) {
		return id
	}
	for _, s := range e.s.Sessions {
		if s == id {
			return id
		}
	}
	if len(e.s.Sessions) < maxSessions {
		e.s.Sessions = append(e.s.Sessions, id)
	}
	s := fact.Session{ID: id, Kind: fact.Main, StartedAt: at}
	if parent != "" {
		s.Kind, s.Parent = fact.Subagent, parent
	}
	e.out.Sessions = append(e.out.Sessions, s)
	return id
}

// line reads what a timed line says beyond its message: a compaction, a
// pr-link, the time.
func (e *emitter) line(l line, raw []byte, at time.Time, off int64) *factLine {
	var fl factLine
	_ = json.Unmarshal(raw, &fl) //nolint:errcheck // it parsed as a line already
	if at.After(e.s.At) {
		e.s.At = at
	}
	if !inRange(at) {
		return &fl
	}
	switch {
	case l.Type == "system" && l.Subtype == "compact_boundary":
		c := fact.Compaction{Session: e.session(l, &fl, at), At: at, Offset: off}
		if m := fl.Compact; m != nil {
			c.Trigger, c.PreTokens, c.PostTokens, c.Dropped = cut(m.Trigger, 32), m.Pre, m.Post, m.Dropped
		}
		e.out.Compactions = append(e.out.Compactions, c)
	case l.Type == "pr-link" && fl.PRRepo != "" && fl.PRNumber > 0:
		s := e.session(l, &fl, at)
		repo := cut(fl.PRRepo, 200)
		e.out.PRs = append(e.out.PRs, fact.PR{Repo: repo, Number: fl.PRNumber, Session: s, At: at, Offset: off})
		e.out.Work = append(e.out.Work, fact.Work{Session: s, How: fact.PRLink, Ticket: repo + "#" + strconv.FormatInt(fl.PRNumber, 10), At: at, Offset: off})
	}
	return &fl
}

// cost is a cost-state line, which has no time: it takes the newest
// line's.
func (e *emitter) cost(raw []byte, off int64) {
	var c costState
	if json.Unmarshal(raw, &c) != nil || c.SessionID == "" || !inRange(e.s.At) {
		return
	}
	millis := func(f *float64) *int64 {
		if f == nil || *f < 0 {
			return nil
		}
		n := int64(*f)
		return &n
	}
	for _, model := range slices.Sorted(maps.Keys(c.Models)) {
		u := c.Models[model]
		if model == "" {
			continue
		}
		e.out.Totals = append(e.out.Totals, fact.Total{Session: cut(c.SessionID, maxID), Model: cut(model, 100), In: u.In, Out: u.Out,
			Thinking: u.Thinking, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, WebSearches: u.Web, CostUSD: u.Cost,
			LinesAdded: c.Added, LinesRemoved: c.Removed, APIMillis: millis(c.API), APIMillisNoRetry: millis(c.APINoRetry),
			ToolMillis: millis(c.Tool), At: e.s.At, Offset: off})
	}
}

// assistant is an assistant line: an API call, counted once however many
// lines its message spans, or an API error, which is no call.
func (e *emitter) assistant(l line, fl *factLine, at time.Time, off int64) (call string) {
	msg := l.Message
	if !inRange(at) {
		return ""
	}
	if msg.Model == synthetic {
		if s := str(fl.Error); s != "" || fl.IsAPIError {
			e.out.Failures = append(e.out.Failures, fact.Failure{Session: e.session(l, fl, at), Kind: failure(s, fl.APIErrorStatus),
				Detail: cut(first(str(fl.APIError), s), 64), At: at, Offset: off})
		}
		return ""
	}
	if msg.ID == "" || msg.Model == "" {
		return ""
	}
	var u usage
	if msg.Usage != nil {
		u = *msg.Usage
	}
	c := fact.Call{ID: cut(msg.ID, maxID), Session: e.session(l, fl, at), Seq: off, At: at, Model: cut(msg.Model, 100),
		RequestedModel: cut(fl.RequestedModel, 100), Effort: cut(str(fl.Effort), 32), Branch: cut(fl.GitBranch, 200),
		StopReason: cut(msg.StopReason, 32), Sidechain: l.IsSidechain,
		In: max(u.Input, 0), Out: max(u.Output, 0), CacheRead: max(u.CacheRead, 0), Offset: off}
	if !l.IsSidechain {
		c.Prompt = e.s.Prompt
	}
	if u.Tier != nil {
		c.ServiceTier = cut(*u.Tier, 32)
	}
	if u.Speed != nil {
		c.Speed = cut(*u.Speed, 32)
	}
	if u.Geo != nil {
		c.Endpoint = cut(*u.Geo, 64)
	}
	if u.Details != nil {
		c.Thinking = max(u.Details.Thinking, 0)
	}
	if u.Server != nil {
		c.WebSearches = max(u.Server.Web, 0)
	}
	if u.Split != nil {
		c.Cache5m, c.Cache1h = max(u.Split.M5, 0), max(u.Split.H1, 0)
	} else {
		c.Cache5m = max(u.CacheWrite, 0)
	}
	for i := range e.s.Calls {
		if e.s.Calls[i].ID == c.ID {
			// a later line of the same message: its output so far, which
			// only grows, and the first line's place
			k := &e.s.Calls[i]
			k.raise(c)
			if q, ok := e.queue[c.ID]; ok {
				o := &e.out.Calls[q]
				o.Out, o.Thinking, o.WebSearches, o.StopReason = k.Out, k.Thinking, k.WebSearches, k.StopReason
			} else {
				e.queue[c.ID] = len(e.out.Calls)
				e.out.Calls = append(e.out.Calls, k.call())
			}
			return c.ID
		}
	}
	if len(e.s.Calls) < recentCalls {
		e.s.Calls = append(e.s.Calls, kept(c))
	} else { // the oldest dropped, in place: a window that slid along its array would hold an array of twice its size
		copy(e.s.Calls, e.s.Calls[1:])
		e.s.Calls[recentCalls-1] = kept(c)
	}
	e.queue[c.ID] = len(e.out.Calls)
	e.out.Calls = append(e.out.Calls, c)
	return c.ID
}

// raise is k with what a later line of its message says.
func (k *recentCall) raise(c fact.Call) {
	k.Out, k.Thinking, k.WebSearches = max(k.Out, c.Out), max(k.Thinking, c.Thinking), max(k.WebSearches, c.WebSearches)
	k.StopReason = first(c.StopReason, k.StopReason)
}

// failure is an API error's kind, by its code and its HTTP status.
func failure(code string, status int) string {
	switch {
	case code == "rate_limit" || status == 429:
		return fact.RateLimit
	case code == "overloaded" || status == 529:
		return fact.Overloaded
	}
	return fact.APIError
}

// action is a tool call of call, on the line at Src: kept open until its
// result.
func (e *emitter) action(l line, fl *factLine, call string, bl block, in input, at time.Time, src span) {
	off := src.At
	if call == "" || bl.ID == "" || bl.Name == "" {
		return
	}
	a := fact.Action{ID: cut(bl.ID, maxID), Call: call, Session: e.session(l, fl, at), At: at, Tool: cut(bl.Name, 200),
		Target: cut(redact.Shapes().String(target(bl.Name, in)), MaxTarget), TargetSum: digest(bl.Input), Offset: off}
	if server, _, ok := MCPName(bl.Name); ok {
		a.MCPServer = cut(server, 100)
	}
	switch bl.Name {
	case toolBash:
		a.Async = in.Background
	case toolAgent, toolTask:
		a.Async = in.Background
	case toolMonitor, toolWorkflow:
		a.Async = true
	case toolSendMessage:
		var text string
		_ = json.Unmarshal(in.Message, &text) //nolint:errcheck // a message not read is one of 0 bytes
		e.out.Messages = append(e.out.Messages, fact.Message{Action: a.ID, Bytes: int64(len(text)),
			ToName: cut(redact.Shapes().String(in.To), 200), Summary: cut(redact.Shapes().String(in.Summary), MaxTarget), TextSum: keyOf(cut(text, MaxText)),
			LineBytes: src.N})
	}
	e.out.Actions = append(e.out.Actions, a)
	k := fact.Action{ID: a.ID, Call: a.Call, Session: a.Session, At: a.At, Tool: cut(a.Tool, 64), Offset: a.Offset}
	for i := range e.s.Open {
		if e.s.Open[i].ID == a.ID {
			e.s.Open[i] = k
			return
		}
	}
	e.s.Open = append(e.s.Open, k)
	if len(e.s.Open) > MaxOpen {
		e.s.Open = e.s.Open[1:] // as Calls' window
	}
}

// digest is the sha256 of a tool's input, compacted: one target hit again
// is one digest whatever its spacing.
func digest(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return nil
	}
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return nil
	}
	s := sha256.Sum256(b.Bytes())
	return s[:]
}

// result is a tool call's result: how it ended, where, how many bytes came
// back into context (as the transcript holds them, JSON-escaped), and the
// subagent an Agent call started.
func (e *emitter) result(bl block, raw json.RawMessage, at time.Time, off int64) {
	i := -1
	for k := range e.s.Open {
		if e.s.Open[k].ID == cut(bl.ToolUseID, maxID) {
			i = k
			break
		}
	}
	if i < 0 || !inRange(at) {
		return
	}
	a := e.s.Open[i]
	e.s.Open = append(e.s.Open[:i:i], e.s.Open[i+1:]...)
	ok, n, where := !bl.IsError, int64(len(bl.Content)), off
	a.OK, a.ResultBytes, a.ResultOffset = &ok, &n, &where
	a.EndedAt = at
	if at.Before(a.At) {
		a.EndedAt = a.At
	}
	var ur useResult
	if a.Tool == toolAgent || a.Tool == toolTask || a.Tool == toolSendMessage {
		_ = json.Unmarshal(raw, &ur) //nolint:errcheck // toolUseResult is a string for some tools
	}
	if a.Tool == toolAgent || a.Tool == toolTask {
		a.Spawned = cut(ur.AgentID, maxID)
	}
	e.out.Actions = append(e.out.Actions, a)
	if a.Tool == toolSendMessage {
		// its message id, and whether it went, as the view's Sent has them
		sent := ok && (ur.Success == nil || *ur.Success)
		e.out.Messages = append(e.out.Messages, fact.Message{Action: a.ID, MsgID: cut(ur.MsgID, maxID), OK: &sent})
	}
}

// prompt is a user line that set a turn going on the main thread.
func (e *emitter) prompt(l line, fl *factLine, at time.Time, off int64) {
	if l.PromptID == "" || !inRange(at) {
		return
	}
	origin := str(fl.TurnOrigin)
	if origin == "" && l.Origin != nil {
		origin = strings.ReplaceAll(l.Origin.Kind, "-", "_")
	}
	if origin == "" {
		origin = "unknown"
	}
	e.out.Prompts = append(e.out.Prompts, fact.Prompt{ID: cut(l.PromptID, maxID), Session: e.session(l, fl, at), Origin: cut(origin, 32),
		PermissionMode: cut(l.PermissionMode, 64), At: at, Offset: off})
}

// str is raw as a JSON string, "" when it is not one.
func str(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}
