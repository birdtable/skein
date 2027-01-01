package perf

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"time"
)

// A Talk writes one session's made-up transcript, a tool call at a time, in
// the shape and at the sizes Claude writes one: of 25 real ones of 4 to 12
// MB each, a call had about 37 KB around it, a tool's answer and what was
// attached to the prompt each about a quarter of it.
type Talk struct {
	Session, Cwd string
	r            *rand.Rand
	bulk         string // what each text is cut from
	n            int
}

// NewTalk is session's transcript in cwd, none of it written yet. One seed
// writes one transcript.
func NewTalk(session, cwd string, seed uint64) *Talk {
	const letters = "abcdefghijklmnopqrstuvwxyz ABCDEFGHIJKLMNOPQRSTUVWXYZ 0123456789 .,:;-_/()"
	r := rand.New(rand.NewPCG(seed, 5277)) //nolint:gosec // a made-up transcript
	b := make([]byte, 64<<10)
	for i := range b {
		b[i] = letters[r.IntN(len(letters))]
	}
	return &Talk{Session: session, Cwd: cwd, r: r, bulk: string(b)}
}

// text is about n bytes of the talk's made-up words.
func (k *Talk) text(n int) string {
	n = n/2 + k.r.IntN(n)
	from := k.r.IntN(len(k.bulk) - n)
	return k.bulk[from : from+n]
}

// Call writes one tool call of the session to w, made at: the prompt's
// attachment, Claude's thinking and call, and the tool's answer. Every
// twelfth is a message to another agent, and every eighth begins with a
// prompt and ends with words of Claude's own.
func (k *Talk) Call(w io.Writer, at time.Time) error {
	k.n++
	id, use := fmt.Sprintf("msg_%s_%d", k.Session, k.n), fmt.Sprintf("toolu_%s_%d", k.Session, k.n)
	call := talkBlock{Type: "tool_use", ID: use, Name: bashTool, Input: map[string]string{"command": k.text(2800), "description": k.text(60)}}
	if k.n%12 == 0 {
		call.Name, call.Input = "SendMessage", map[string]string{"to": "builder-1", "summary": k.text(40), "message": k.text(1500)}
	}
	says := func(b talkBlock) talkLine {
		const claude = "assistant"
		return talkLine{Type: claude, Message: &talkMessage{ID: id, Role: claude, Model: "claude-opus-4-5", Content: []talkBlock{b},
			Usage: map[string]int{"input_tokens": 4, "output_tokens": 100 + k.r.IntN(900), "cache_read_input_tokens": 90_000 + k.r.IntN(50_000), "cache_creation_input_tokens": k.r.IntN(9000)}}}
	}
	told := func(content any) talkLine {
		const person = "user"
		return talkLine{Type: person, Message: &talkMessage{Role: person, Content: content}}
	}
	answer := k.text(8600)
	answered := told([]talkBlock{{Type: "tool_result", ToolUseID: use, Content: answer}})
	answered.Result = map[string]string{"stdout": answer[:len(answer)/2], "stderr": ""}
	lines := []talkLine{
		{Type: "attachment", Attachment: &talkBlock{Type: "context", Content: k.text(10_000)}},
		says(talkBlock{Type: "thinking", Thinking: new(string), Signature: k.text(4000)}),
		says(call),
		answered,
		{Type: "api-request", Request: k.text(7000)},
	}
	if k.n%8 == 1 {
		lines = append([]talkLine{told(k.text(4000))}, lines...)
	}
	if k.n%8 == 0 {
		lines = append(lines, says(talkBlock{Type: "text", Text: k.text(2000)}))
	}
	var b strings.Builder
	out := json.NewEncoder(&b)
	for i, l := range lines {
		l.Session, l.Cwd, l.UUID = k.Session, k.Cwd, fmt.Sprintf("%s-%d-%d", k.Session, k.n, i)
		l.At = at.Add(time.Duration(i) * 100 * time.Millisecond).UTC().Format(time.RFC3339Nano)
		if err := out.Encode(l); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// The lines of a transcript, as Claude writes them.
type (
	talkLine struct {
		Type       string            `json:"type"`
		Session    string            `json:"sessionId"`
		Cwd        string            `json:"cwd"`
		UUID       string            `json:"uuid"`
		At         string            `json:"timestamp"`
		Message    *talkMessage      `json:"message,omitempty"`
		Attachment *talkBlock        `json:"attachment,omitempty"`
		Result     map[string]string `json:"toolUseResult,omitempty"`
		Request    string            `json:"request,omitempty"`
	}
	talkMessage struct {
		ID      string         `json:"id,omitempty"`
		Role    string         `json:"role"`
		Model   string         `json:"model,omitempty"`
		Content any            `json:"content"`
		Usage   map[string]int `json:"usage,omitempty"`
	}
	talkBlock struct {
		Type      string            `json:"type"`
		ID        string            `json:"id,omitempty"`
		Name      string            `json:"name,omitempty"`
		Input     map[string]string `json:"input,omitempty"`
		Thinking  *string           `json:"thinking,omitempty"`
		Signature string            `json:"signature,omitempty"`
		Text      string            `json:"text,omitempty"`
		ToolUseID string            `json:"tool_use_id,omitempty"`
		Content   string            `json:"content,omitempty"`
	}
)
