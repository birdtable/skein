// Package transcript reads Claude Code's session transcripts,
// ~/.claude/projects/<folder>/<session>.jsonl, read-only and streaming: a
// line at a time, a long line skipped rather than held, so a month of them
// reads in bounded memory. What it keeps is who,
// what and when: turns, tokens, tool steps with a short target, the
// messages sent and received across sessions, MCP calls, background work
// and subagents. Never a tool's input beyond its target, never its output,
// never thinking.
//
// The transcript's format is Claude's and undocumented, so every field is
// read loosely: a line that does not parse is counted as torn and skipped,
// and a field that is not there leaves its value unread.
package transcript

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The bounds that keep a month of transcripts in bounded memory.
const (
	MaxLine     = 4 << 20 // a longer line (an image, a huge paste) is skipped and counted
	MaxSteps    = 500     // the newest tool steps kept per file
	MaxMessages = 2000    // the newest messages kept per file, each way
	MaxText     = 8 << 10 // a message's text, cut here
	MaxTarget   = 120     // a step's target: a path, a command's first 120 characters
	// MaxKeys bounds each of the parser's indexes (open calls, MCP hours,
	// background ids, minutes): a file that would pass it is a file no
	// session writes, and what it would add is counted in Dropped.
	MaxKeys = 100_000
)

// The kinds of background work, and the statuses it is read in.
const (
	KindShell    = spec.BackgroundShell
	KindMonitor  = spec.BackgroundMonitor
	KindWorkflow = spec.BackgroundWorkflow
	KindSubagent = spec.BackgroundSubagent

	StatusLaunched  = "launched"  // returned at once, and runs on
	StatusRunning   = "running"   // a foreground call with no result yet
	StatusCompleted = "completed" // its result, or a notification, says so
	StatusFailed    = "failed"
)

const blockText = "text"

// synthetic is the model of a line Claude writes for an API error: no call.
const synthetic = "<synthetic>"

// The tools whose input or result is read beyond a target.
const (
	toolBash        = "Bash"
	toolMonitor     = "Monitor"
	toolWorkflow    = "Workflow"
	toolAgent       = "Agent"
	toolTask        = "Task" // the Agent tool's older name
	toolSendMessage = "SendMessage"
)

// The line types a transcript holds that are read here.
const (
	lineUser      = "user"
	lineAssistant = "assistant"
)

// The values a parser reads are spec's: the view and the report name
// them there, and never this package.
type (
	// Tokens are the four counts of a turn's usage.
	Tokens = spec.TranscriptTokens
	// A Minute is what one minute of a session held.
	Minute = spec.TranscriptMinute
	// A Step is one tool call.
	Step = spec.TranscriptStep
	// Sent is a SendMessage call.
	Sent = spec.TranscriptSent
	// Received is a cross-session message.
	Received = spec.TranscriptReceived
	// MCPCall is one hour's calls of one MCP tool.
	MCPCall = spec.TranscriptMCP
	// Background is a shell, a monitor, a workflow or a subagent the
	// session launched.
	Background = spec.TranscriptBackground
	// A File is what one transcript held, as far as it was read.
	File = spec.TranscriptFile
)

// A Parser reads a transcript a chunk at a time and keeps what it read, so
// a file that grows is read from where it stopped.
type Parser struct {
	f       File
	pending map[string]pend // tool calls with no result yet, by id
	opened  []string        // their ids, oldest first: at most MaxOpen, as the emitter's
	seen    [8]reply        // the last replies: Claude repeats one per content block
	seenAt  int
	turnID  string // the prompt id of the last turn counted
	mcp     map[mcpKey]*MCPCall
	bgByID  map[string]int // background task ids to their index
	// msgIDs are the peer messages read, by id, the newest recentMsgs of
	// them in msgRing: Claude writes one more than one way, a line or two
	// apart
	msgIDs  map[string]bool
	msgRing []string
	e       *emitter // nil: no facts
	carry   []byte   // a line cut by the end of the last chunk
	skip    bool     // inside a line longer than MaxLine
	// fed is the file offset of the next byte fed, and lineAt where the
	// line in carry starts: what a checkpoint resumes from.
	fed, lineAt int64
	// moved is when the main thread last moved on: an assistant line or a
	// prompt. A call still pending from before it is no longer in flight:
	// its result was never written, as for an interrupted call.
	moved time.Time
	// stepBase and sentBase are how many steps and sends fell out of the
	// window: a pend's step and sent count from the file's first, so a call
	// moves no pend down when the window does.
	stepBase, sentBase int
	// work is the steps copied and the pending calls walked by toolUse: a
	// count its test holds flat over a transcript's length, never a clock.
	work int
}

// A span is where in the file a line sits, newline and all.
type span = spec.TranscriptSpan

// keyOf is a message text's Key.
func keyOf(text string) string {
	if text == "" {
		return ""
	}
	h := sha256.Sum256([]byte(strings.Join(strings.Fields(text), " ")))
	return hex.EncodeToString(h[:16])
}

// src is the span of the line being read.
func (p *Parser) src() span { return span{At: p.lineAt, N: p.fed - p.lineAt} }

// A reply is one of the last replies read: its message id, its minute,
// and the output counted for it, which a later line of it may raise.
type reply struct {
	ID     string
	Minute int64
	Out    int64
}

type pend struct {
	step int // the step's number from the file's first, -1 for none
	mcp  *mcpKey
	sent int // the send's number from the file's first, -1 for none
	bg   int // index into Background, -1 for none
	at   time.Time
}

type mcpKey struct {
	hour         int64
	server, tool string
}

// NewParser is a parser for the transcript at path.
func NewParser(path string) *Parser {
	return &Parser{f: File{Path: path, Minutes: map[int64]*Minute{}}, pending: map[string]pend{},
		mcp: map[mcpKey]*MCPCall{}, bgByID: map[string]int{}, msgIDs: map[string]bool{}}
}

// Feed reads r to its end. Only whole lines are read: a last line with no
// newline is kept and read on the next Feed, since Claude may be writing it.
func (p *Parser) Feed(r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		chunk, err := br.ReadSlice('\n')
		if len(chunk) > 0 {
			p.feed(chunk)
		}
		switch {
		case err == nil:
		case errors.Is(err, bufio.ErrBufferFull):
		case errors.Is(err, io.EOF):
			return nil
		default:
			return err
		}
	}
}

// take is one piece of a line, from ReadSlice: the whole line when it ends
// in a newline and fits the buffer, a piece of it otherwise.
func (p *Parser) take(chunk []byte) {
	if len(p.carry) == 0 && !p.skip {
		p.lineAt = p.fed
	}
	p.fed += int64(len(chunk))
	end := chunk[len(chunk)-1] == '\n'
	if p.skip {
		if end {
			p.skip = false
		}
		return
	}
	if !end || len(p.carry) > 0 {
		if len(p.carry)+len(chunk) > MaxLine {
			p.carry, p.f.Long = p.carry[:0], p.f.Long+1
			p.skip = !end
			return
		}
		p.carry = append(p.carry, chunk...)
		if !end {
			return
		}
		chunk, p.carry = p.carry, nil
	}
	p.line(bytes.TrimSpace(chunk))
}

// Pending is a line cut short at the end of what was fed, not yet read.
func (p *Parser) Pending() int { return len(p.carry) }

// line is one transcript line, read loosely.
type line struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	Timestamp        string          `json:"timestamp"`
	SessionID        string          `json:"sessionId"`
	Cwd              string          `json:"cwd"`
	IsSidechain      bool            `json:"isSidechain"`
	IsMeta           bool            `json:"isMeta"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	PermissionMode   string          `json:"permissionMode"`
	PromptID         string          `json:"promptId"`
	Message          *message        `json:"message"`
	ToolUseResult    json.RawMessage `json:"toolUseResult"`
	// Origin is where a prompt came from: a person, a peer session, a task
	// notification. A peer's carries its name, the text and the message id
	// the sender's result names, read on 2026-10-20 in Claude 2.1.304's own
	// transcripts (C-6).
	Origin     *origin `json:"origin"`
	Attachment *struct {
		Type   string  `json:"type"`
		Origin *origin `json:"origin"`
	} `json:"attachment"`
}

type origin struct {
	Kind  string `json:"kind"`
	From  string `json:"from"`
	Name  string `json:"name"`
	Body  string `json:"body"`
	MsgID string `json:"msg_id"`
}

type message struct {
	ID         string          `json:"id"`
	Role       string          `json:"role"`
	Model      string          `json:"model"`
	StopReason string          `json:"stop_reason"`
	Content    json.RawMessage `json:"content"`
	Usage      *usage          `json:"usage"`
}

// usage is an API call's usage. The view reads the four counts; the facts
// read the rest.
type usage struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	Split      *struct {
		M5 int64 `json:"ephemeral_5m_input_tokens"`
		H1 int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
	Details *struct {
		Thinking int64 `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
	Server *struct {
		Web int64 `json:"web_search_requests"`
	} `json:"server_tool_use"`
	Tier  *string `json:"service_tier"`
	Speed *string `json:"speed"`
	Geo   *string `json:"inference_geo"` // where the call was served: the call's Endpoint
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// recentMsgs is how many peer message ids a parser remembers.
const recentMsgs = 64

// gap is how long a session is quiet before its next line counts as a
// start again: a resume, read where no hook says it.
const gap = 30 * time.Minute

func (p *Parser) line(b []byte) {
	if len(b) == 0 {
		return
	}
	p.f.Lines++
	var l line
	if err := json.Unmarshal(b, &l); err != nil {
		p.f.Torn++
		return
	}
	if p.e != nil && l.Type == "cost-state" {
		p.e.cost(b, p.lineAt)
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return // a line with no time (a summary, a snapshot) says nothing about when
	}
	at = at.UTC()
	var fl *factLine
	if p.e != nil {
		fl = p.e.line(l, b, at, p.lineAt)
	}
	if p.f.First.IsZero() || at.Before(p.f.First) {
		p.f.First = at
	}
	if p.f.Last.IsZero() || at.Sub(p.f.Last) > gap {
		p.f.Starts = append(p.f.Starts, at)
		if p.e != nil && inRange(at) {
			p.e.out.Starts = append(p.e.out.Starts, fact.Start{At: at, Offset: p.lineAt})
		}
	}
	if at.After(p.f.Last) {
		p.f.Last = at
	}
	if p.f.SessionID == "" {
		p.f.SessionID = l.SessionID
	}
	if p.f.Cwd == "" {
		p.f.Cwd = l.Cwd
	}
	if l.Type == lineUser && !l.IsSidechain && l.PermissionMode != "" && !at.Before(p.f.ModeAt) {
		p.f.Mode, p.f.ModeAt = cut(l.PermissionMode, 64), at
	}
	switch {
	case l.Type == "system" && l.Subtype == "compact_boundary":
		p.f.Compactions = append(p.f.Compactions, at)
	case l.Type == "attachment" && l.Attachment != nil && l.Attachment.Type == "queued_command" && !l.IsSidechain:
		// A message that arrived mid-turn, queued for the next tool call.
		p.peer(l, fl, l.Attachment.Origin, at)
	case l.Message == nil:
	case l.Type == lineAssistant:
		p.assistant(l, fl, at)
	case l.Type == lineUser:
		p.user(l, fl, at)
	}
}

func (p *Parser) minute(at time.Time) *Minute {
	k := at.Unix() / 60
	m := p.f.Minutes[k]
	if m == nil {
		m = &Minute{}
		if !p.room(len(p.f.Minutes)) {
			return m // counted, and held by no one
		}
		p.f.Minutes[k] = m
	}
	return m
}

// room is whether an index of n keys may take one more, counting it in
// Dropped when it may not.
func (p *Parser) room(n int) bool {
	if n < MaxKeys {
		return true
	}
	p.f.Dropped++
	return false
}

func (p *Parser) assistant(l line, fl *factLine, at time.Time) {
	msg := l.Message
	if msg.Model != "" && !l.IsSidechain && msg.Model != synthetic {
		p.f.Model = msg.Model
	}
	u, isCall := replyOf(msg, at)
	fresh := isCall && !p.repeat(msg.ID, at, u.Output)
	if fresh {
		m := p.minute(at)
		m.Tokens.Add(Tokens{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite})
		if !l.IsSidechain {
			m.Replies++
			m.Context, m.HasContext = u.Input+u.CacheRead+u.CacheWrite, true
		}
	}
	call := ""
	if p.e != nil {
		call = p.e.assistant(l, fl, at, p.lineAt)
	}
	if l.IsSidechain && p.e == nil {
		return // a subagent's own steps: the view does not show them
	}
	if at.After(p.moved) && !l.IsSidechain {
		p.moved = at
	}
	var blocks []block
	if json.Unmarshal(msg.Content, &blocks) != nil {
		return
	}
	for _, bl := range blocks {
		switch {
		case bl.Type == blockText && !l.IsSidechain:
			if t := strings.TrimSpace(bl.Text); t != "" {
				p.f.LastText, p.f.LastSrc = cut(t, MaxText), p.src()
			}
		case bl.Type == "tool_use":
			var in input
			_ = json.Unmarshal(bl.Input, &in) //nolint:errcheck // a tool with no input we read has no target
			if !l.IsSidechain {
				p.toolUse(bl, in, at, cut(l.SessionID, maxID))
			}
			if p.e != nil {
				p.e.action(l, fl, call, bl, in, at, p.src())
			}
		}
	}
}

// replyOf is a message's usage, and whether it is a reply: an API call, as
// the index's calls are. An API error, or a line with no message id or
// model, is none. A cache write is its 5-minute and 1-hour parts
// where the usage splits it.
func replyOf(msg *message, at time.Time) (usage, bool) {
	var u usage
	if msg.Usage != nil {
		u = *msg.Usage
	}
	if u.Split != nil {
		u.CacheWrite = u.Split.M5 + u.Split.H1
	}
	return u, msg.ID != "" && msg.Model != "" && msg.Model != synthetic && inRange(at)
}

// repeat is whether id was the id of one of the last few replies: Claude
// writes a line per content block of one reply, each with the reply's
// usage, so a reply's tokens are counted once. Its output grows from line
// to line, and is the largest a line gave, as the index's calls keep it.
func (p *Parser) repeat(id string, at time.Time, out int64) bool {
	for i := range p.seen {
		s := &p.seen[i]
		if s.ID != id {
			continue
		}
		if m := p.f.Minutes[s.Minute]; m != nil && out > s.Out {
			m.Tokens.Output += out - s.Out
		}
		s.Out = max(s.Out, out) // with no minute held too: a checkpoint carries it to a parser that holds one
		return true
	}
	p.seen[p.seenAt%len(p.seen)] = reply{ID: id, Minute: at.Unix() / 60, Out: out}
	p.seenAt++
	return false
}

// input is the part of a tool's input a target is drawn from. Nothing else
// of it is kept.
type input struct {
	Command      string          `json:"command"`
	Background   bool            `json:"run_in_background"`
	FilePath     string          `json:"file_path"`
	Path         string          `json:"path"`
	NotebookPath string          `json:"notebook_path"`
	Pattern      string          `json:"pattern"`
	URL          string          `json:"url"`
	Query        string          `json:"query"`
	To           string          `json:"to"`
	Message      json.RawMessage `json:"message"`
	Summary      string          `json:"summary"`
	SubagentType string          `json:"subagent_type"`
	Description  string          `json:"description"`
	Name         string          `json:"name"`
	Skill        string          `json:"skill"`
}

func (p *Parser) toolUse(bl block, in input, at time.Time, sess string) {
	st := Step{ID: bl.ID, At: at, Tool: bl.Name, Target: target(bl.Name, in)}
	pd := pend{step: p.stepBase + len(p.f.Steps), sent: -1, bg: -1, at: at}
	p.addStep(st)
	p.minute(at).Tools++
	if server, tool, ok := MCPName(bl.Name); ok {
		k := mcpKey{at.Truncate(time.Hour).Unix(), server, tool}
		c := p.mcp[k]
		if c == nil && p.room(len(p.mcp)) {
			c = &MCPCall{Hour: at.Truncate(time.Hour), Server: server, Tool: tool}
			p.mcp[k] = c
		}
		if c != nil {
			c.Calls++
			c.Last = at
			pd.mcp = &k
		}
	}
	switch bl.Name {
	case toolSendMessage:
		var text string
		if json.Unmarshal(in.Message, &text) != nil {
			text = ""
		}
		text = cut(text, MaxText)
		p.f.Sent = append(p.f.Sent, Sent{At: at, To: in.To, Text: text, Key: keyOf(text), Summary: cut(in.Summary, MaxTarget), Src: p.src(), Use: bl.ID})
		if len(p.f.Sent) > MaxMessages {
			// a send still pending keeps its number: sentBase moves
			p.f.Sent = p.f.Sent[1:]
			p.sentBase++
		}
		pd.sent = p.sentBase + len(p.f.Sent) - 1
	case toolBash:
		if in.Background {
			pd.bg = p.launch(Background{Kind: KindShell, What: command(in.Command), Start: at, Status: StatusLaunched, Async: true, Use: bl.ID}, sess)
		}
	case toolMonitor:
		pd.bg = p.launch(Background{Kind: KindMonitor, What: first(cut(in.Description, MaxTarget), command(in.Command)), Start: at, Status: StatusLaunched, Async: true, Use: bl.ID}, sess)
	case toolWorkflow:
		pd.bg = p.launch(Background{Kind: KindWorkflow, What: cut(first(in.Name, in.Description), MaxTarget), Start: at, Status: StatusLaunched, Async: true, Use: bl.ID}, sess)
	case toolAgent, toolTask:
		pd.bg = p.launch(Background{Kind: KindSubagent, What: cut(join(in.SubagentType, in.Description), MaxTarget), Start: at, Status: StatusRunning, Async: in.Background, Use: bl.ID}, sess)
	}
	p.open(bl.ID, pd)
}

// addStep keeps st as the newest step, the oldest falling out at MaxSteps.
// The window slides in a buffer of up to twice its size, so the steps are
// copied once per MaxSteps calls rather than on every call.
func (p *Parser) addStep(st Step) {
	if n := len(p.f.Steps) - MaxSteps + 1; n > 0 {
		p.f.Steps = p.f.Steps[n:]
		p.stepBase += n
	}
	if len(p.f.Steps) == cap(p.f.Steps) {
		buf := make([]Step, len(p.f.Steps), min(max(2*len(p.f.Steps), 16), 2*MaxSteps))
		p.work += copy(buf, p.f.Steps)
		p.f.Steps = buf
	}
	p.f.Steps = append(p.f.Steps, st)
}

// step is the step numbered n from the file's first, nil when it fell out.
func (p *Parser) step(n int) *Step {
	if i := n - p.stepBase; n >= 0 && i >= 0 && i < len(p.f.Steps) {
		return &p.f.Steps[i]
	}
	return nil
}

// open keeps a tool call until its result: the newest MaxOpen, as the
// emitter keeps them, so a result past them is joined to no step here and
// to no action there.
func (p *Parser) open(id string, pd pend) {
	if _, open := p.pending[id]; !open {
		p.opened = append(p.opened, id)
	}
	p.pending[id] = pd
	for len(p.opened) > MaxOpen {
		delete(p.pending, p.opened[0])
		p.opened = p.opened[1:]
	}
}

func (p *Parser) launch(b Background, sess string) int {
	b.Sess, b.Off = sess, p.lineAt
	p.f.Background = append(p.f.Background, b)
	p.background(len(p.f.Background) - 1)
	return len(p.f.Background) - 1
}

// background is a Background's whole state now, as a fact: each line that
// changes it says it again.
func (p *Parser) background(i int) {
	b := p.f.Background[i]
	if p.e == nil || b.Use == "" || !inRange(b.Start) {
		return
	}
	f := fact.Background{Action: cut(b.Use, maxID), Session: b.Sess, Kind: b.Kind, What: cut(redact.Shapes().String(b.What), MaxTarget),
		Status: cut(b.Status, 64), Task: cut(b.ID, maxID), At: b.Start, Async: b.Async, Offset: b.Off}
	if b.End != nil && inRange(*b.End) {
		f.EndedAt = *b.End
		if f.EndedAt.Before(f.At) {
			f.EndedAt = f.At
		}
	}
	if b.Tokens != nil && *b.Tokens >= 0 {
		f.Tokens = b.Tokens
	}
	p.e.out.Backgrounds = append(p.e.out.Backgrounds, f)
}

// received is a message another session sent, as a fact, at seq among its
// line's.
func (p *Parser) received(l line, fl *factLine, r Received, seq int) {
	if p.e == nil || !inRange(r.At) {
		return
	}
	src := p.src()
	p.e.out.Received = append(p.e.out.Received, fact.Received{Session: p.e.session(l, fl, r.At), From: cut(redact.Shapes().String(r.From), 200),
		TextSum: r.Key, MsgID: cut(r.MsgID, maxID), Seq: seq, At: r.At, LineBytes: src.N, Offset: src.At})
}

// taskID is the id a background launch's result names.
var taskID = regexp.MustCompile(`(?i)\bID:\s*["']?([A-Za-z0-9][A-Za-z0-9_-]{2,63})`)

// notice is a task notification Claude adds when background work ends.
var (
	noticeID     = regexp.MustCompile(`<task-id>\s*([^<\s]+)\s*</task-id>`)
	noticeStatus = regexp.MustCompile(`<status>\s*([a-z_ ]+?)\s*</status>`)
	crossSession = regexp.MustCompile(`(?s)<cross-session-message\b([^>]*)>(.*?)(?:</cross-session-message>|$)`)
	fromAttr     = regexp.MustCompile(`\bfrom\s*=\s*"([^"]*)"`)
)

func (p *Parser) user(l line, fl *factLine, at time.Time) {
	if l.IsSidechain && p.e == nil {
		return
	}
	if p.e != nil && !l.IsSidechain && l.PromptID != "" {
		p.e.s.Prompt = cut(l.PromptID, maxID)
	}
	content := l.Message.Content
	var text string
	if json.Unmarshal(content, &text) == nil {
		if !l.IsSidechain {
			p.prompt(l, fl, text, at)
		}
		return
	}
	var blocks []block
	if json.Unmarshal(content, &blocks) != nil {
		return
	}
	var texts []string
	results := false
	for _, bl := range blocks {
		switch bl.Type {
		case "tool_result":
			results = true
			if p.e != nil {
				p.e.result(bl, l.ToolUseResult, at, p.lineAt)
			}
			if !l.IsSidechain {
				p.result(bl, l.ToolUseResult, at)
			}
		case blockText:
			texts = append(texts, bl.Text)
		}
	}
	if !results && len(texts) > 0 && !l.IsSidechain {
		p.prompt(l, fl, strings.Join(texts, "\n"), at)
	}
}

// prompt is a user line that is not a tool's result: a turn, unless it is
// Claude's own (a compaction's summary, a meta line), and a cross-session
// message when it carries the wrapper.
func (p *Parser) prompt(l line, fl *factLine, text string, at time.Time) {
	if strings.Contains(text, "<task-notification>") {
		p.notice(text, at)
	}
	switch {
	case l.IsCompactSummary:
		return
	case l.Origin != nil && l.Origin.Kind == "peer":
		// Another session's message, at the start of a turn.
		p.turn(l, fl, at)
		p.peer(l, fl, l.Origin, at)
		return
	case l.IsMeta && (l.Origin == nil || l.Origin.Kind != "task-notification"):
		return // Claude's own: a local command, a reminder
	}
	if !l.IsSidechain && at.After(p.moved) {
		p.moved = at
	}
	p.turn(l, fl, at)
	for i, m := range crossSession.FindAllStringSubmatch(text, -1) {
		from := ""
		if a := fromAttr.FindStringSubmatch(m[1]); a != nil {
			from = a[1]
		}
		text := cut(strings.TrimSpace(m[2]), MaxText)
		r := Received{At: at, From: from, Text: text, Key: keyOf(text), Src: p.src()}
		p.received(l, fl, r, i)
		p.f.Received = append(p.f.Received, r)
		if len(p.f.Received) > MaxMessages {
			p.f.Received = p.f.Received[1:]
		}
	}
}

// turn is a prompt line, a turn when it names a prompt other than the
// last turn's, as the index's prompts are keyed: a local command names
// none, and an interrupt names the turn it stopped.
func (p *Parser) turn(l line, fl *factLine, at time.Time) {
	if l.PromptID == "" || !inRange(at) {
		return
	}
	if id := cut(l.PromptID, maxID); id != p.turnID {
		p.turnID = id
		p.minute(at).Turns++
	}
	if p.e != nil {
		p.e.prompt(l, fl, at, p.lineAt)
	}
}

// peer is a peer session's message, by its origin. One message id is read
// once, though Claude may write it more than one way.
func (p *Parser) peer(l line, fl *factLine, o *origin, at time.Time) {
	if o == nil || o.Kind != "peer" {
		return
	}
	if o.MsgID != "" {
		if p.msgIDs[o.MsgID] {
			return
		}
		if len(p.msgRing) >= recentMsgs {
			delete(p.msgIDs, p.msgRing[0])
			p.msgRing = p.msgRing[1:]
		}
		p.msgIDs[o.MsgID] = true
		p.msgRing = append(p.msgRing, o.MsgID)
	}
	text := cut(strings.TrimSpace(o.Body), MaxText)
	r := Received{At: at, From: first(o.Name, o.From), Text: text, Key: keyOf(text), MsgID: o.MsgID, Src: p.src()}
	p.received(l, fl, r, 0)
	p.f.Received = append(p.f.Received, r)
	if len(p.f.Received) > MaxMessages {
		p.f.Received = p.f.Received[1:]
	}
}

func (p *Parser) notice(text string, at time.Time) {
	id := noticeID.FindStringSubmatch(text)
	if id == nil {
		return
	}
	i, ok := p.bgByID[id[1]]
	if !ok {
		return
	}
	b := &p.f.Background[i]
	end := at
	b.End = &end
	b.Status = StatusCompleted
	if s := noticeStatus.FindStringSubmatch(text); s != nil {
		b.Status = strings.Clone(s[1])
	}
	p.background(i)
}

// useResult is the part of toolUseResult the view reads.
type useResult struct {
	Status      string `json:"status"`
	Success     *bool  `json:"success"`
	MsgID       string `json:"msg_id"`
	TotalTokens *int64 `json:"totalTokens"`
	AgentID     string `json:"agentId"`
	ShellID     string `json:"backgroundTaskId"`
}

func (p *Parser) result(bl block, raw json.RawMessage, at time.Time) {
	pd, ok := p.pending[bl.ToolUseID]
	if !ok {
		return
	}
	delete(p.pending, bl.ToolUseID)
	p.opened = slices.DeleteFunc(p.opened, func(id string) bool { return id == bl.ToolUseID })
	good := !bl.IsError
	ms := at.Sub(pd.at).Milliseconds()
	if st := p.step(pd.step); st != nil {
		st.OK, st.Millis = &good, &ms
	}
	if !good {
		p.minute(at).Errors++
	}
	if pd.mcp != nil && !good {
		if c := p.mcp[*pd.mcp]; c != nil {
			c.Errors++
		}
	}
	var ur useResult
	_ = json.Unmarshal(raw, &ur) //nolint:errcheck // toolUseResult is a string for some tools
	if i := pd.sent - p.sentBase; pd.sent >= 0 && i >= 0 && i < len(p.f.Sent) {
		s := &p.f.Sent[i]
		s.OK, s.MsgID = &good, ur.MsgID
		if ur.Success != nil && !*ur.Success {
			s.OK = ur.Success
		}
	}
	if pd.bg < 0 || pd.bg >= len(p.f.Background) {
		return
	}
	defer p.background(pd.bg)
	b := &p.f.Background[pd.bg]
	if ur.Status == "async_launched" {
		b.Async = true
	}
	id := first(ur.AgentID, ur.ShellID)
	if id == "" {
		if m := taskID.FindStringSubmatch(resultText(bl.Content)); m != nil {
			id = strings.Clone(m[1])
		}
	}
	if id != "" {
		b.ID = id
		if _, seen := p.bgByID[id]; seen || p.room(len(p.bgByID)) {
			p.bgByID[id] = pd.bg
		}
	}
	switch {
	case !good:
		b.Status, b.End = StatusFailed, &at
	case b.Async:
		if b.Kind == KindSubagent {
			b.Status = StatusLaunched
		}
	default:
		// A foreground subagent's result is its end.
		b.Status, b.End = StatusCompleted, &at
		if ur.Status != "" && ur.Status != StatusCompleted {
			b.Status = ur.Status
		}
		b.Tokens = ur.TotalTokens
	}
}

// resultText is a tool result's text, the first 2 KiB, to find a task id.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return cut(s, 2048)
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == blockText {
				return cut(b.Text, 2048)
			}
		}
	}
	return ""
}

// Shed lets go of what only File gives, each of which the facts carry: the minutes, steps, messages,
// compactions, starts and MCP hours. The parser goes on as before, its facts and its checkpoint the
// ones it would have given, and a later File is without them.
func (p *Parser) Shed() {
	f := &p.f
	p.stepBase += len(f.Steps) // a pending call keeps its number, and finds its step gone
	p.sentBase += len(f.Sent)
	f.Steps, f.Sent, f.Received, f.Compactions, f.Starts = nil, nil, nil, nil, nil
	if len(f.Minutes) > 0 {
		f.Minutes = map[int64]*Minute{}
	}
	if len(p.mcp) > 0 {
		p.mcp = map[mcpKey]*MCPCall{}
	}
}

// weight is about how many bytes p holds once it shed: its fixed parts, and the strings and lists
// that grow with what its session does.
func (p *Parser) weight() int64 {
	const fixed, kept = 4 << 10, 200 // a parser with its digest; an entry of a list or a map, with its short strings
	f := &p.f
	n := fixed + cap(p.carry) + len(f.LastText) + kept*(len(p.pending)+len(p.msgRing)+2*len(f.Background))
	if p.e != nil {
		n += len(p.e.head) + kept*(cap(p.e.s.Calls)+2*len(p.e.s.Open)+len(p.e.s.Sessions))
	}
	return int64(n)
}

// File is what the parser has read so far, as a copy that later Feeds
// leave alone.
func (p *Parser) File() *File {
	f := p.f
	f.Minutes = make(map[int64]*Minute, len(p.f.Minutes))
	for k, v := range p.f.Minutes {
		c := *v
		f.Minutes[k] = &c
	}
	f.Steps = append([]Step(nil), p.f.Steps...)
	f.Sent = append([]Sent(nil), p.f.Sent...)
	f.Received = append([]Received(nil), p.f.Received...)
	f.Compactions = append([]time.Time(nil), p.f.Compactions...)
	f.Starts = append([]time.Time(nil), p.f.Starts...)
	f.Background = append([]Background(nil), p.f.Background...)
	f.MCP = make([]MCPCall, 0, len(p.mcp))
	for _, c := range p.mcp {
		f.MCP = append(f.MCP, *c)
	}
	f.Open = nil
	var open *pend
	for _, q := range p.pending {
		if p.step(q.step) != nil && (open == nil || q.at.After(open.at)) {
			open = &q
		}
	}
	// a call the thread moved on from is no longer in flight
	if open != nil && !open.at.Before(p.moved) {
		s := *p.step(open.step)
		f.Open = &s
	}
	return &f
}

// MCPName splits mcp__<server>__<tool>, and a plugin's
// mcp__plugin_<plugin>_<server>__<tool>, into the server and the tool.
func MCPName(name string) (server, tool string, ok bool) {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return "", "", false
	}
	server, tool, ok = strings.Cut(rest, "__")
	if !ok || server == "" || tool == "" {
		return "", "", false
	}
	return server, tool, true
}

// target is a step's short target: a path, a pattern, the first
// characters of a command, a message's addressee. Never more of the input.
func target(tool string, in input) string {
	var t string
	switch tool {
	case toolBash:
		return command(in.Command)
	case "Read", "Write", "Edit", "MultiEdit":
		t = in.FilePath
	case "NotebookEdit":
		t = first(in.NotebookPath, in.FilePath)
	case "Grep", "Glob":
		t = first(in.Pattern, in.Path)
	case "WebFetch":
		t = in.URL
	case "WebSearch":
		t = in.Query
	case toolSendMessage:
		t = in.To
	case toolAgent, toolTask:
		t = join(in.SubagentType, in.Description)
	case "Skill":
		t = first(in.Skill, in.Name)
	case toolMonitor, toolWorkflow:
		t = first(in.Name, in.Description)
	}
	return cut(t, MaxTarget)
}

// command is a command's first line as it is read: past a leading env and
// what it sets or unsets, which is often all 120 characters hold, and cut
// with "…" where it goes on.
func command(s string) string {
	s = firstLine(s)
	if f := strings.Fields(s); len(f) > 1 && f[0] == "env" {
		i := 1
	args:
		for i < len(f) {
			switch {
			case f[i] == "-u" && i+1 < len(f):
				i += 2
			case f[i] == "-i", f[i] == "-", strings.HasPrefix(f[i], "-u"), strings.Contains(f[i], "="):
				i++
			default:
				break args
			}
		}
		if i < len(f) {
			s = strings.Join(f[i:], " ")
		}
	}
	// and past the shell's own leading assignments, "S=/tmp/x; node $S/run"
	// or "G=1 go test", up to the first quote, which Fields cannot read
	if f := strings.Fields(s); len(f) > 1 {
		i := 0
		for i < len(f)-1 && (assignment(f[i]) || f[i] == ";" || f[i] == "&&") {
			i++
		}
		if i > 0 {
			s = strings.Join(f[i:], " ")
		}
	}
	if len(s) <= MaxTarget {
		return s
	}
	return cut(s, MaxTarget-len("…")) + "…"
}

// assignment is one word that sets a shell variable, "NAME=value" or
// "NAME=value;", with no quote in it.
func assignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" || strings.ContainsAny(w, `"'`+"`") {
		return false
	}
	for i, c := range name {
		letter := c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.Clone(s[:i]) // a part kept as it is keeps the whole script in memory
	}
	return s
}

func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func join(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + ": " + b
}

// cut is s at most n bytes, on a character boundary. What is cut is a copy: a step's target kept as
// a part of its input would keep the whole input in memory.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8Start(s[n]) {
		n--
	}
	return strings.Clone(s[:n])
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
