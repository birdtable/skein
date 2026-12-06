package hooks

import "github.com/birdtable/skein/internal/kernel/spec"

// toolAfter adds to a finished tool call's line what the next model call's
// apportioned share is computed from: the
// response's size and whether it succeeded, two numbers, never its
// content. A PostToolUse with no response records
// neither, so the feeder reads them unread, never 0 bytes or a success
// (R5). A PostToolUseFailure says it failed, whatever response it has.
func toolAfter(d map[string]any, event string, in spec.Event) {
	if in.Result != nil {
		d["result_bytes"], d["ok"] = in.Result.Bytes, in.Result.OK
	}
	if event == EvPostToolUseFailure {
		d["ok"] = false
	}
}
