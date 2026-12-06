// Package transcript reads the Codex CLI's rollout, the JSONL file a
// session writes one line per item, into the facts the index takes
// (kernel/fact), as the Claude reader does for Claude's transcript and
// sharing nothing with it. Each line is {timestamp, type, payload}. A kind
// the reader knows becomes the fact it says, or none where it says nothing
// the index keeps (an answer's text, a reasoning summary); a kind it does
// not know is kept in Native by its kind and where it is, so nothing the
// file said is dropped unseen. No fact holds text Codex wrote: ids, counts,
// times, a tool's name and a digest of its arguments.
package transcript

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// A Rollout is what one rollout file said: its facts, the lines of a kind
// the reader does not know, and End, the byte after the last whole line,
// where a reader picks up a file that is still being written. Checkpoint
// gives the state a reader resumed at End needs (checkpoint.go).
type Rollout struct {
	Facts  fact.Facts
	Native []Native
	End    int64
	next   continuation
}

// A Native is one line of a kind the reader does not know: its kind, as
// type or type/payload type, where its line starts and how long it is. Its
// text is not kept.
type Native struct {
	Kind   string
	Offset int64
	Bytes  int64
}

// Malformed is the kind of a whole line that is not a rollout line.
const Malformed = "malformed"

// The rollout's line kinds, and the payload kinds under them the reader
// turns into facts.
const (
	kindSessionMeta  = "session_meta"
	kindTurnContext  = "turn_context"
	kindResponseItem = "response_item"
	kindEventMsg     = "event_msg"
	kindCompacted    = "compacted"
)

// known is whether kind, type/payload type, is one the reader knows that
// makes no fact, and so is not Native: a turn's text, whose user turn is
// event_msg/user_message, a reasoning summary, and a task's start and end.
func known(kind string) bool {
	switch kind {
	case kindResponseItem + "/message", kindResponseItem + "/reasoning",
		kindEventMsg + "/agent_message", kindEventMsg + "/agent_reasoning",
		kindEventMsg + "/task_started", kindEventMsg + "/task_complete":
		return true
	}
	return false
}

type line struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type payload struct {
	Type string `json:"type"`
	// session_meta
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	// turn_context
	Model string `json:"model"`
	// response_item function_call, custom_tool_call, their outputs
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Input     string          `json:"input"`
	CallID    string          `json:"call_id"`
	Output    json.RawMessage `json:"output"`
	// event_msg token_count
	Info *struct {
		Total usage `json:"total_token_usage"`
		Last  usage `json:"last_token_usage"`
	} `json:"info"`
}

// usage is a token_count's counts. Codex's input counts the cached input
// with it, and its output the reasoning.
type usage struct {
	Input     int64 `json:"input_tokens"`
	Cached    int64 `json:"cached_input_tokens"`
	Output    int64 `json:"output_tokens"`
	Reasoning int64 `json:"reasoning_output_tokens"`
	Total     int64 `json:"total_tokens"`
}

// reader is one file's read, its state across lines.
type reader struct {
	out     Rollout
	session string
	model   string
	prompt  string
	seq     int64
	total   usage
	actions map[string]int // an action in out.Facts.Actions by its call id
	// carried are the actions a checkpoint held open, by call id: read
	// before it, so not in out.Facts.Actions until their output ends them
	carried map[string]fact.Action
}

// Read reads the rollout in r from its start. A last line with no newline
// is left unread, End before it. A line that is not a rollout line is
// Native, Malformed, and the read goes on.
func Read(r io.Reader) (Rollout, error) {
	return (&reader{actions: map[string]int{}, carried: map[string]fact.Action{}}).read(r, 0)
}

// read reads r, whose first byte is the file's off'th, to its last whole
// line.
func (rd *reader) read(r io.Reader, off int64) (Rollout, error) {
	br := bufio.NewReader(r)
	for {
		b, err := br.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return rd.out, err
		}
		if len(b) == 0 || b[len(b)-1] != '\n' {
			rd.out.End = off
			rd.out.next = rd.continuation()
			return rd.out, nil
		}
		rd.line(bytes.TrimSuffix(b, []byte("\n")), off, int64(len(b)))
		off += int64(len(b))
	}
}

// line reads one whole line, at off and n bytes long with its newline.
func (rd *reader) line(b []byte, off, n int64) {
	native := func(kind string) { rd.out.Native = append(rd.out.Native, Native{Kind: kind, Offset: off, Bytes: n}) }
	var l line
	if err := json.Unmarshal(b, &l); err != nil || l.Type == "" {
		native(Malformed)
		return
	}
	var p payload
	if len(l.Payload) > 0 && json.Unmarshal(l.Payload, &p) != nil {
		native(l.Type)
		return
	}
	at := when(l.Timestamp)
	f := &rd.out.Facts
	switch kind := l.Type + "/" + p.Type; {
	case l.Type == kindSessionMeta:
		rd.session = p.ID
		start := when(p.Timestamp)
		if start.IsZero() {
			start = at
		}
		f.Sessions = append(f.Sessions, fact.Session{ID: p.ID, Kind: fact.Main, StartedAt: start})
		f.Starts = append(f.Starts, fact.Start{At: at, Offset: off})
	case l.Type == kindTurnContext:
		rd.model = p.Model
	case l.Type == kindCompacted:
		f.Compactions = append(f.Compactions, fact.Compaction{Session: rd.session, At: at, Offset: off})
	case kind == kindEventMsg+"/user_message":
		rd.prompt = rd.session + "/" + strconv.FormatInt(off, 10)
		f.Prompts = append(f.Prompts, fact.Prompt{ID: rd.prompt, Session: rd.session, Origin: "user", At: at, Offset: off})
	case kind == kindEventMsg+"/token_count":
		rd.tokens(p, at, off)
	case kind == kindResponseItem+"/function_call", kind == kindResponseItem+"/custom_tool_call":
		args := p.Arguments
		if p.Type == "custom_tool_call" {
			args = p.Input
		}
		sum := sha256.Sum256([]byte(args))
		delete(rd.carried, p.CallID)
		rd.actions[p.CallID] = len(f.Actions)
		f.Actions = append(f.Actions, fact.Action{
			ID: p.CallID, Call: rd.callID(rd.seq + 1), Session: rd.session, At: at,
			Tool: p.Name, TargetSum: sum[:], Offset: off,
		})
	case kind == kindResponseItem+"/function_call_output", kind == kindResponseItem+"/custom_tool_call_output":
		i, ok := rd.actions[p.CallID]
		if c, was := rd.carried[p.CallID]; !ok && was {
			i, ok = len(f.Actions), true
			f.Actions = append(f.Actions, c)
			delete(rd.carried, p.CallID)
		}
		if !ok {
			native(kind)
			return
		}
		a := &f.Actions[i]
		resOff, resBytes := off, int64(len(p.Output))
		a.EndedAt, a.ResultOffset, a.ResultBytes = at, &resOff, &resBytes
		delete(rd.actions, p.CallID)
	case known(kind):
	default:
		if p.Type == "" {
			native(l.Type)
			return
		}
		native(kind)
	}
}

// tokens reads a token_count as one API call: a count with no info, or
// whose running total has not moved since the last, is the same call told
// again and makes none. The call's input leaves the cached input out, as
// CacheRead holds it, and Thinking is the reasoning share of its output.
func (rd *reader) tokens(p payload, at time.Time, off int64) {
	if p.Info == nil || p.Info.Total == rd.total {
		return
	}
	rd.total = p.Info.Total
	u := p.Info.Last
	rd.seq++
	rd.out.Facts.Calls = append(rd.out.Facts.Calls, fact.Call{
		ID: rd.callID(rd.seq), Session: rd.session, Prompt: rd.prompt, Seq: rd.seq, At: at, Model: rd.model,
		In: u.Input - u.Cached, Out: u.Output, Thinking: u.Reasoning, CacheRead: u.Cached, Offset: off,
	})
}

// callID is the id of the session's seq'th call: Codex names none.
func (rd *reader) callID(seq int64) string { return rd.session + "#" + strconv.FormatInt(seq, 10) }

// when is a line's timestamp, zero where it has none or none Go reads.
func when(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
