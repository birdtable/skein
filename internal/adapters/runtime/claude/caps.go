package claude

import "github.com/birdtable/skein/internal/kernel/spec"

// Declared is Claude's declaration of every capability, the one table plan,
// doctor and the contract suite read: each with its state and what in this
// adapter holds it, or why it is off. Caps, the older set of six, stays a
// subset of what is on here.
func Declared() spec.Caps {
	on := func(why string) spec.CapEntry { return spec.CapEntry{State: spec.CapOn, Reason: why} }
	return spec.Caps{
		spec.CapStatus: {State: spec.CapOn, Rung: spec.RungHooks,
			Reason: "the hook events first, then a live record per session and claude agents --json"},
		spec.CapSessionID:         on("--session-id takes the id skein mints at launch"),
		spec.CapResume:            on("--resume on the session the binding names"),
		spec.CapBrief:             on("the SessionStart hook's additional context"),
		spec.CapBriefAfterCompact: on("SessionStart fires again after a compaction, with its source compact"),
		spec.CapGuardDynamic:      on("a PreToolUse hook's reply can deny the call"),
		spec.CapGuardClosed:       on("a hook can be told to block when it fails: onFailure block"),
		spec.CapAskBlock:          on("a PreToolUse hook can refuse a question to a person"),
		spec.CapWakeIdle:          on("the FileChanged hook on the inbox reaches an idle session"),
		spec.CapStopBlock:         on("a Stop hook's block holds a busy session for its stand-down"),
		spec.CapWaiting:           on(`says "waiting on you" in its hook events and its list`),
		spec.CapMessaging:         {State: spec.CapPartial, Reason: messagingGap},
		spec.CapContextControl:    on("--autocompact at the roster's context"),
		spec.CapStrictMCP:         on("--strict-mcp-config, and disableClaudeAiConnectors in the settings file"),
		spec.CapAccount: {State: spec.CapOff,
			Reason: "the runtime reads no account: usage is read from the account switcher, outside the runtime"},
		spec.CapAttach:        on("claude attach, and Remote Control"),
		spec.CapProcess:       on("its process is in the process table, read through ps"),
		spec.CapOutputRewrite: on("the PostToolUse hook may replace a tool's output, built-in and MCP tools alike"),
	}
}
