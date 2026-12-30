package claude

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MaxInput is the most of a payload read: a tool's input can be large, and
// a hook that reads without a bound can be made to hang.
const MaxInput = 4 << 20

// payload is the part of Claude's hook payload skein reads (hooks, Common
// input fields and each event's own). A key Claude leaves out is empty.
// Nothing outside this package names these keys, so a change to Claude's
// payload is a change here alone.
type payload struct {
	SessionID      string          `json:"session_id"`
	TranscriptPath string          `json:"transcript_path"`
	Cwd            string          `json:"cwd"`
	Event          string          `json:"hook_event_name"`
	PermissionMode string          `json:"permission_mode"`
	Source         string          `json:"source"`
	Model          string          `json:"model"`
	ToolName       string          `json:"tool_name"`
	ToolInput      json.RawMessage `json:"tool_input"`
	ToolUseID      string          `json:"tool_use_id"`
	ToolResponse   json.RawMessage `json:"tool_response"`
	Prompt         string          `json:"prompt"`
	Notification   string          `json:"notification_type"`
	Message        string          `json:"message"`
	StopActive     bool            `json:"stop_hook_active"`
	Background     json.RawMessage `json:"background_tasks"`
	Error          string          `json:"error"`
	// LastText is the last thing the session said, which on a failed turn is
	// the error's own words.
	LastText  string `json:"last_assistant_message"`
	FilePath  string `json:"file_path"`
	Trigger   string `json:"trigger"`
	Reason    string `json:"reason"`
	AgentID   string `json:"agent_id"`
	AgentType string `json:"agent_type"`
	// CommandName and CommandArgs are a typed command's, on
	// UserPromptExpansion: its name as the runtime resolved it and the rest
	// of the line.
	CommandName string `json:"command_name"`
	CommandArgs string `json:"command_args"`
}

// otherAccount begins what Claude Code answers in a session whose stored
// login is no longer the machine's, after a switch of account. The turn's
// error type, invalid_request, is many errors', so the words tell it.
const otherAccount = "This session belongs to another account"

// ReadEvent reads one payload from r, bounded by MaxInput, and parses it.
// Empty input is an empty event, which every handler reads as nothing
// known. PrintMode is a claude -p session's: Claude sets
// CLAUDE_CODE_ENTRYPOINT=sdk-cli in each of its hooks.
func ReadEvent(r io.Reader) (spec.Event, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxInput+1))
	if err != nil {
		return spec.Event{}, err
	}
	e, err := ParseEvent(b)
	e.PrintMode = os.Getenv("CLAUDE_CODE_ENTRYPOINT") == "sdk-cli" //nolint:forbidigo // Claude's own variable, which its hooks alone carry
	return e, err
}

// ParseEvent is raw, one hook payload as Claude wrote it, in skein's words,
// the payload kept whole in Raw. A payload larger than MaxInput or not JSON
// is an error; an empty one is an empty event.
func ParseEvent(raw []byte) (spec.Event, error) {
	if len(raw) > MaxInput {
		return spec.Event{}, errors.New("the payload is larger than skein reads")
	}
	if len(raw) == 0 {
		return spec.Event{Background: -1}, nil
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return spec.Event{}, err
	}
	e := spec.Event{
		Kind: p.Event, Session: p.SessionID, Raw: raw,
		Cwd: p.Cwd, Transcript: p.TranscriptPath, Source: p.Source, Model: p.Model,
		Tool: p.ToolName, ToolUse: p.ToolUseID, Prompt: p.Prompt, Typed: typed(p),
		CommandName: p.CommandName, CommandArgs: p.CommandArgs,

		Notification: p.Notification, StopActive: p.StopActive,
		Background: backgroundCount(p.Background), Error: p.Error, File: p.FilePath,
		Trigger: p.Trigger, Reason: p.Reason, Agent: p.AgentID, AgentType: p.AgentType,
	}
	e.OtherAccount = p.Event == "StopFailure" && strings.HasPrefix(strings.TrimSpace(p.LastText), otherAccount)
	e.Command, e.Target = toolReads(p.ToolInput)
	e.CommandRead = commandRead(p.ToolInput)
	e.Send = sendOf(p.ToolInput)
	e.Result = resultOf(p.ToolResponse)
	if p.Event == eventPostToolUse {
		e.Check = checkOf(p)
	}
	e.Output = outputOf(p.ToolResponse)
	return e, nil
}

// outputOf is the text a tool response gives the model: a string response
// as it is, and a shell tool's object its stdout, then its stderr on a line
// of its own where it has any. Any other shape has no text skein rewrites,
// so it is "".
func outputOf(in json.RawMessage) string {
	var v any
	if len(in) == 0 || json.Unmarshal(in, &v) != nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		return v
	case map[string]any:
		out, isText := v["stdout"].(string)
		if !isText {
			return ""
		}
		errText, ok := v["stderr"].(string) // a stderr of another type says nothing
		if ok && errText != "" {
			if out != "" {
				out += "\n"
			}
			out += errText
		}
		return out
	}
	return ""
}

// resultOf is a tool response's size and its error flag, the content
// dropped (12.1 principle 3): a string response is its text's bytes, any
// other its JSON's as written, and one that says is_error or success
// false failed. No response, or null, is nil: unread.
func resultOf(in json.RawMessage) *spec.ToolResult {
	var v any
	if len(in) == 0 || json.Unmarshal(in, &v) != nil || v == nil {
		return nil
	}
	r := spec.ToolResult{Bytes: len(in), OK: true}
	switch v := v.(type) {
	case string:
		r.Bytes = len(v)
	case map[string]any:
		failed, _ := v["is_error"].(bool) // a flag of another type says nothing
		ok, said := v["success"].(bool)
		r.OK = !failed && (ok || !said)
	}
	return &r
}

// typed is the prompt as skein reads a typed command: on an
// expansion, which alone carries a command's name, skein's focus or
// unfocus by its qualified name, skein:focus, is written from that name and
// its arguments as /skein:focus 1h, the one form talk reads; any other
// prompt is as it came. A short focus is not taken as skein's: the payload
// names its source as "plugin" without saying which, and holds nothing of
// the expanded skill to tell, so another plugin's sole /focus would open a
// window it never asked for. skein's own skill, expanded by a short /focus,
// finds no line from the hook and says the focus is not set and what to
// type.
func typed(p payload) string {
	name, ok := strings.CutPrefix(p.CommandName, names.Tool+":")
	if !ok {
		return p.Prompt
	}
	switch name {
	case "focus", "unfocus":
		return strings.TrimSpace("/" + names.Tool + ":" + name + " " + p.CommandArgs)
	}
	return p.Prompt
}

// toolReads is a tool input's shell command and, for any other tool, the
// first of its file path, path, receiver and pattern: what a step reached.
func toolReads(in json.RawMessage) (command, target string) {
	var t struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
		Pattern  string `json:"pattern"`
		To       string `json:"to"`
	}
	_ = json.Unmarshal(in, &t) //nolint:errcheck // an input of another shape has no command and no target
	for _, s := range []string{t.FilePath, t.Path, t.To, t.Pattern} {
		if s != "" {
			return t.Command, s
		}
	}
	return t.Command, ""
}

// commandRead is whether a tool input says its shell command as text, or, as
// a Monitor on a socket does, that it runs none.
func commandRead(in json.RawMessage) bool {
	var t struct {
		Command *string         `json:"command"`
		WS      json.RawMessage `json:"ws"`
	}
	return json.Unmarshal(in, &t) == nil && (t.Command != nil || len(t.WS) > 0)
}

// checkOf is a finished CronCreate's one-shot, its id and next fire time
// from the response and its prompt from the input, or a CronDelete's id.
func checkOf(p payload) spec.ScheduledCheck {
	var in struct {
		ID     string `json:"id"`
		Prompt string `json:"prompt"`
	}
	var out struct {
		ID        string `json:"id"`
		Recurring *bool  `json:"recurring"`
		Next      int64  `json:"nextFireAt"`
	}
	_ = json.Unmarshal(p.ToolInput, &in) //nolint:errcheck // an input of another shape sets no check
	switch p.ToolName {
	case "CronDelete":
		return spec.ScheduledCheck{Dropped: in.ID}
	case "CronCreate":
		if json.Unmarshal(p.ToolResponse, &out) != nil || out.ID == "" || out.Next <= 0 || out.Recurring == nil || *out.Recurring {
			return spec.ScheduledCheck{}
		}
		return spec.ScheduledCheck{ID: out.ID, Prompt: in.Prompt, At: time.UnixMilli(out.Next).UTC()}
	}
	return spec.ScheduledCheck{}
}

// sendOf is the tool input read as a SendMessage's.
func sendOf(in json.RawMessage) spec.Send {
	var s struct {
		To             string `json:"to"`
		Message        string `json:"message"`
		NotifyWhenIdle bool   `json:"notify_when_idle"`
		Summary        string `json:"summary"`
	}
	_ = json.Unmarshal(in, &s) //nolint:errcheck // an input that isn't SendMessage's sends nothing
	return spec.Send{To: s.To, Message: s.Message, NotifyWhenIdle: s.NotifyWhenIdle, Summary: s.Summary}
}

// backgroundCount is how many background tasks a Stop lists, -1 unread.
func backgroundCount(b json.RawMessage) int {
	if len(b) == 0 {
		return -1
	}
	var l []json.RawMessage
	if json.Unmarshal(b, &l) != nil {
		return -1
	}
	return len(l)
}
