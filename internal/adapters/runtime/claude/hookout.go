package claude

// How a rewritten tool output is written for Claude: PostToolUse's
// updatedToolOutput, which replaces what the model reads of a tool's output
// and must match the tool's own output shape, or Claude reads the original
// (hooks, PostToolUse decision control). Each tool's shape is one row of
// toolShapes; a tool with no row passes as the tool gave it.

import (
	"io"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// postToolUseOut is PostToolUse's answer with a replacement.
type postToolUseOut struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		UpdatedToolOutput any    `json:"updatedToolOutput"`
	} `json:"hookSpecificOutput"`
}

// bashOutput is the Bash tool's output shape: the rewritten text is its
// stdout, with nothing on stderr.
type bashOutput struct {
	Stdout      string `json:"stdout"`
	Stderr      string `json:"stderr"`
	Interrupted bool   `json:"interrupted"`
	IsImage     bool   `json:"isImage"`
}

// toolShapes is each tool's output shape, by the tool's name, made from the
// rewritten text.
func toolShapes() map[string]func(text string) any {
	return map[string]func(text string) any{
		"Bash": func(text string) any { return bashOutput{Stdout: text} },
	}
}

// encodeToolOutput writes o as PostToolUse's updatedToolOutput, in the
// shape of o's tool. No rewrite, an empty one, and a tool with no shape
// here write nothing, so the model reads the output as the tool gave it.
func encodeToolOutput(o *spec.ToolOutput, w io.Writer) error {
	if o == nil || o.Text == "" {
		return nil
	}
	shape, ok := toolShapes()[o.Tool]
	if !ok {
		return nil
	}
	var out postToolUseOut
	out.HookSpecificOutput.HookEventName = eventPostToolUse
	out.HookSpecificOutput.UpdatedToolOutput = shape(o.Text)
	return line(w, out)
}
