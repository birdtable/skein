package hookask

import "time"

// Runtime is the runtime word on the hook line.
const Runtime = "claude"

// The runtime's event names (hooks).
const (
	EvSessionStart        = "SessionStart"
	EvUserPromptSubmit    = "UserPromptSubmit"
	EvUserPromptExpansion = "UserPromptExpansion"
	EvPreToolUse          = "PreToolUse"
	EvPostToolUse         = "PostToolUse"
	EvPostToolUseFailure  = "PostToolUseFailure"
	EvPermissionRequest   = "PermissionRequest"
	EvNotification        = "Notification"
	EvStop                = "Stop"
	EvStopFailure         = "StopFailure"
	EvSubagentStart       = "SubagentStart"
	EvSubagentStop        = "SubagentStop"
	EvPreCompact          = "PreCompact"
	EvPostCompact         = "PostCompact"
	EvPreModelSwitch      = "PreModelSwitch"
	EvPostModelSwitch     = "PostModelSwitch"
	EvElicitation         = "Elicitation"
	EvElicitationResult   = "ElicitationResult"
	EvFileChanged         = "FileChanged"
	EvSessionEnd          = "SessionEnd"
)

// WakeAtBind is the word after SessionStart on its second entry, the one
// that delivers the notes held while the session started (#398, B-600).
const WakeAtBind = "wake"

// WaitAtStop is the word after Stop on its second entry, the one that
// waits while the session sits at its prompt and wakes it when a watched
// file changes.
const WaitAtStop = "wait"

// Timeouts, in seconds, each the hook's own (hooks, timeout). Recording is
// D1's 2 seconds; a plain tool call's entry keeps that window for its first
// ask and holds 12, room to wait out an Engine's restart (RestartWait)
// before it refuses; SessionStart reads git for the brief, and one cut off
// leaves its session no brief and nothing watched; a gate may fetch
// the phase within a fetch's limit, tried twice (D6, B-496), and then read
// what a push carries; SessionEnd shares the runtime's 1.5 second budget;
// the bind's wake waits for the brief's answer and then for the runtime's
// watch; the stop's wait lasts a day, past which a session at its prompt
// waits for FileChanged alone.
const (
	TimeoutRecord = 2
	TimeoutTool   = 12
	TimeoutBrief  = 20
	TimeoutGuard  = 40
	TimeoutEnd    = 1
	TimeoutWake   = 5
	TimeoutBind   = TimeoutBrief + 10
	TimeoutWait   = 86400
)

// Margin is what an entry keeps of its budget for itself: its deadline is
// the budget less this, so the entry answers before the runtime would kill
// it.
const Margin = 500 * time.Millisecond

// Budget is the budget in seconds of the entry for event and guard (the
// word after the event, "" on a plain entry). The plugin's hooks.json and
// each hook program's deadline read it, so they never differ.
func Budget(event, guard string) int {
	switch {
	case event == EvPreToolUse && guard != "":
		return TimeoutGuard
	case event == EvPreToolUse:
		return TimeoutTool
	case event == EvSessionStart && guard == WakeAtBind:
		return TimeoutBind
	case event == EvStop && guard == WaitAtStop:
		return TimeoutWait
	case event == EvSessionStart:
		return TimeoutBrief
	case event == EvSessionEnd:
		return TimeoutEnd
	case event == EvFileChanged:
		return TimeoutWake
	}
	return TimeoutRecord
}

// Own is whether the entry for event and guard is one only skein's own hook
// answers, never put to the Engine: the session's start and its brief, a
// watched file's change and the wait at a stop.
func Own(event, guard string) bool {
	return SkeinRuns(event) || (event == EvStop && guard == WaitAtStop)
}

// SkeinRuns is whether the plugin runs skein itself for event's entries: Own's
// but the wait at a stop, which the small hook program waits out in a
// fraction of skein's memory.
func SkeinRuns(event string) bool {
	return event == EvSessionStart || event == EvFileChanged
}
