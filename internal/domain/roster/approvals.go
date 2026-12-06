package roster

// levels.<name>.approvals: whether approvals are on for the agents a level
// of autonomy governs. Off is the default, and with approvals off there is
// no local key and no identity step (ruling 56), so a developer who never
// turns them on never meets either. check reads the key, plan says which
// agents it governs, and the version hashes it, so turning it on is a new
// version; nothing asks for an approval, and no key is made.

import (
	"maps"
	"slices"
	"strings"
)

// ApprovalsKey is the key's dotted name, inside a level's table.
const ApprovalsKey = "levels.<name>.approvals"

// ApprovalsConfigKey is the key's name in an agent's effective config, as
// the version hashes it.
const ApprovalsConfigKey = "approvals"

// DefaultApprovals is the key where a level leaves it out: off.
const DefaultApprovals = false

// ApprovalsOff is what plan says when no agent is governed by a level
// with approvals on.
const ApprovalsOff = "approvals off"

// approvalsRow is the key as the roster's key table prints it.
func approvalsRow() KeyRow {
	return KeyRow{Name: ApprovalsKey, Class: classOverride, Type: "bool", Levels: levelProject, Default: "false", Proposed: true}
}

// Governed are the agents whose level has approvals on, sorted: on is
// each level's key by the level's name, and autonomy each agent's level by
// the agent's name. An agent whose level is not in on, or names none, is
// not governed.
func Governed(on map[string]bool, autonomy map[string]string) []string {
	var out []string
	for agent, level := range autonomy {
		if on[level] {
			out = append(out, agent)
		}
	}
	slices.Sort(out)
	return out
}

// ApprovalsLine is what plan says of the governed agents: ApprovalsOff
// for none, and otherwise which agents approvals are on for.
func ApprovalsLine(governed []string) string {
	if len(governed) == 0 {
		return ApprovalsOff
	}
	return "approvals on for " + strings.Join(governed, ", ")
}

// WithApprovals is cfg, an agent's effective config as the version hashes
// it, with the key set to on: written false as well as true, so the key is
// always part of the hash and turning it on is a new version. cfg is not
// changed.
func WithApprovals(cfg map[string]any, on bool) map[string]any {
	out := make(map[string]any, len(cfg)+1)
	maps.Copy(out, cfg)
	out[ApprovalsConfigKey] = on
	return out
}
