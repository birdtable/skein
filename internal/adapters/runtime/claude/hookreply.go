package claude

// How a hook's answer is written for Claude (hooks, JSON output): the one
// place the shapes of SessionStart's additionalContext and watchPaths,
// UserPromptExpansion's additionalContext, PreToolUse's deny and Stop's
// block are named. A hook decides in skein's words, a spec.Reply, and hands
// it here, so Claude's shapes change in this file alone.

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The hook events whose answers carry JSON.
const (
	eventSessionStart        = "SessionStart"
	eventUserPromptExpansion = "UserPromptExpansion"
	eventPreToolUse          = "PreToolUse"
	eventPostToolUse         = "PostToolUse"
	eventStop                = "Stop"
	eventPermissionRequest   = "PermissionRequest"
)

// DenyExit is the exit status Claude reads from PreToolUse as a deny when
// no JSON could say so.
const DenyExit = 2

type contextOut struct {
	HookSpecificOutput struct {
		HookEventName     string   `json:"hookEventName"`
		AdditionalContext string   `json:"additionalContext,omitempty"`
		WatchPaths        []string `json:"watchPaths,omitempty"`
	} `json:"hookSpecificOutput"`
}

type expansionOut struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

type preToolUseOut struct {
	HookSpecificOutput struct {
		HookEventName            string `json:"hookEventName"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

// permissionOut is a PermissionRequest hook's answer (hooks,
// PermissionRequest decision control): the dialog is answered for the
// person, deny with the message Claude shows the model.
type permissionOut struct {
	HookSpecificOutput struct {
		HookEventName string `json:"hookEventName"`
		Decision      struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		} `json:"decision"`
	} `json:"hookSpecificOutput"`
}

// Encode writes r to w as the answer to the hook event named event, in the
// JSON Claude reads for it, one line. A Reply that says nothing for the
// event writes nothing. SessionStart carries Brief and Watch (its Path goes
// to the session's env file, envfile.go), UserPromptExpansion Context, PreToolUse Deny, PostToolUse ToolOutput
// (hookout.go) and Stop StopBlock.
func Encode(event string, r spec.Reply, w io.Writer) error {
	switch event {
	case eventSessionStart:
		perr := putPath(envFile(), r.Path) // envfile.go
		if r.Brief == "" && len(r.Watch) == 0 {
			return perr
		}
		var o contextOut
		o.HookSpecificOutput.HookEventName = event
		o.HookSpecificOutput.AdditionalContext = r.Brief
		o.HookSpecificOutput.WatchPaths = r.Watch
		return errors.Join(perr, line(w, o))
	case eventUserPromptExpansion:
		if r.Context == "" {
			return nil
		}
		var o expansionOut
		o.HookSpecificOutput.HookEventName = event
		o.HookSpecificOutput.AdditionalContext = r.Context
		return line(w, o)
	case eventPreToolUse:
		if r.Deny == "" {
			return nil
		}
		var o preToolUseOut
		o.HookSpecificOutput.HookEventName = event
		o.HookSpecificOutput.PermissionDecision = "deny"
		o.HookSpecificOutput.PermissionDecisionReason = r.Deny
		return line(w, o)
	case eventPermissionRequest:
		if r.Deny == "" {
			return nil // the dialog shows, for its person
		}
		var o permissionOut
		o.HookSpecificOutput.HookEventName = event
		o.HookSpecificOutput.Decision.Behavior = "deny"
		o.HookSpecificOutput.Decision.Message = r.Deny
		return line(w, o)
	case eventPostToolUse:
		return encodeToolOutput(r.ToolOutput, w)
	case eventStop:
		if r.StopBlock == "" {
			if r.StopContext == "" {
				return nil
			}
			var o expansionOut
			o.HookSpecificOutput.HookEventName = event
			o.HookSpecificOutput.AdditionalContext = r.StopContext
			return line(w, o)
		}
		return line(w, map[string]string{"decision": "block", "reason": r.StopBlock})
	}
	return nil
}

// EncodeDeny writes r.Deny as PreToolUse's refusal and returns the hook's
// exit status. A deny whose JSON cannot be written is said on errw instead
// and exits DenyExit, which Claude also reads as a deny: a gate that
// cannot speak still refuses.
func EncodeDeny(r spec.Reply, out, errw io.Writer) int {
	if err := Encode(eventPreToolUse, r, out); err != nil {
		_, _ = io.WriteString(errw, r.Deny) //nolint:errcheck // exit 2 is the deny
		return DenyExit
	}
	return 0
}

// line writes v as one JSON line, with <, > and & as they are: the brief is
// text Claude reads, not HTML.
func line(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
