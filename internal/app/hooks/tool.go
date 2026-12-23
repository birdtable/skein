package hooks

// ToolBefore is a PreToolUse's first half (#944, 7.2): it records the step,
// lets the edge's guards answer, and asks the heavy-job slot (D28) about a
// Bash call. The SendMessage guards stay the edge's until the next slices
// compose them here. The slot's answer is Deps.Jobs, which the edge fills
// from machine.toml (hook.MachineJobs): an L1 read the app takes through
// that seam, never by import.

import (
	"context"
	"encoding/json"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ToolBash is the runtime's shell tool, which the gate and the job slot read.
const ToolBash = "Bash"

// The data keys and words of the guards' lines: a job deny's, as the edge's
// guards write theirs, and what a guard could not read.
const (
	keyGuard    = "guard"
	keyDecision = "decision"
	keyReason   = "reason"
	keyWhat     = "what"
	guardJob    = "job"
	decideDeny  = "deny"
)

// ToolBefore records in's step, then asks first, the edge's guards, which
// answer the call themselves and say whether they did, then for a Bash call
// the heavy-job slot. It is the slot's deny, printed as is by the edge, and
// whether the call is answered: by a guard, by the slot, or as a Bash call,
// which nothing after the slot asks about. A record that fails is dropped:
// the hook fails open (R9).
func ToolBefore(ctx context.Context, in spec.Event, d Deps, first func(spec.Event) bool) ([]byte, bool) {
	_ = RecordKind(ctx, in, event.ToolBefore, map[string]any{keyTool: in.Tool, "use_id": in.ToolUse, "target": target(in)}, d) //nolint:errcheck // R9: fails open
	if first != nil && first(in) {
		return nil, true
	}
	if in.Tool != ToolBash || d.Jobs == nil {
		return nil, in.Tool == ToolBash
	}
	out, ok := d.Jobs(in.Command)
	if !ok {
		return nil, true
	}
	_ = RecordKind(ctx, in, event.GuardDecision, map[string]any{keyGuard: guardJob, keyDecision: decideDeny, keyReason: denyReason(out), keyTool: in.Tool}, d) //nolint:errcheck // R9: fails open
	return out, true
}

// target is a step's short target: a path, or "" for a shell call. A
// permission rule may refuse the call after this line is written, and what
// the rule guards is in its command, so no line holds any of it.
func target(in spec.Event) string {
	if in.Command != "" {
		return ""
	}
	return Clip(in.Target, HeadLen)
}

// denyReason is the reason a PreToolUse deny carries, which names the
// wrapper; empty when out is not one (the record then says no reason).
func denyReason(out []byte) string {
	var o struct {
		Hook struct {
			Reason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if json.Unmarshal(out, &o) != nil {
		return ""
	}
	return o.Hook.Reason
}
