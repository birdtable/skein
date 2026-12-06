package claude

import "github.com/birdtable/skein/internal/kernel/spec"

// How Claude hears a stand-down: the FileChanged hook
// wakes an idle session with exit 2 and these words on stderr, which an
// asyncRewake hook shows Claude as a system reminder, and the Stop hook
// blocks a busy session's stop once with the same words. Never typed.

// StandDownWords are what the session is told.
const StandDownWords = "skein: stand down now. Run the standdown skill: write your NOW line, commit, push, then stop."

// StandDownWords are what the session is told (spec.StandDownSayer).
func (*Claude) StandDownWords() string { return StandDownWords }

// StandDownBlock is the Stop's answer that keeps a busy session going to
// stand down.
func (*Claude) StandDownBlock() spec.Reply { return spec.Reply{StopBlock: StandDownWords} }

// WakeExit is the exit status of a wake that tells: 2, which wakes Claude
// even when the session is idle (hooks, asyncRewake).
const WakeExit = 2

// A HookPayload is the part of a hook's payload the stand-down reads.
type HookPayload struct {
	SessionID      string `json:"session_id"`
	StopHookActive bool   `json:"stop_hook_active"`
}
