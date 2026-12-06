package claude

// Claude's own block, [runtime.claude] in a kind's or an agent's file: the
// keys only Claude has. The core carries the block as TOML decoded it and
// never parses it (spec.KeyOwner); this adapter says which keys it holds and
// checks each with the same value checks the core's keys table makes today,
// and the same "Did you mean" through kernel/nearest. allow, deny,
// mcp_strict and message_max are not Claude's: they stay the core's keys.

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.KeyOwner = (*Claude)(nil)

// The keys of Claude's block.
const (
	BlockPermissionMode      = "permission_mode"
	BlockCrossSessionInbound = "cross_session_inbound"
	BlockRemoteControl       = "remote_control"
	BlockChrome              = "chrome"
	BlockPlugins             = "plugins"
)

// PermissionModes are the permission modes skein passes (`claude --help`,
// 2.1.304; sub-agents, permissionMode). bypassPermissions is one a project
// may choose.
func PermissionModes() []string {
	return []string{"default", "manual", "acceptEdits", "plan", "dontAsk", "auto", "bypassPermissions"}
}

// Inbounds are cross_session_inbound's values, Claude's crossSessionInbound
// as it takes them (settings-reference): accept delivers, hold shows a
// notice, refuse drops. Unset is Claude's own, decided per message from the
// two sessions' permission-mode classes.
func Inbounds() []string { return []string{"accept", "hold", "refuse"} }

// OwnedKeys are the five keys of Claude's block: the permission mode, what a
// message from a session in another permission class does, Remote Control,
// Claude in Chrome, and the plugins each level adds.
func (*Claude) OwnedKeys() []spec.OwnedKey {
	return []spec.OwnedKey{
		{Name: BlockPermissionMode, Type: spec.KeyString, Allowed: PermissionModes()},
		{Name: BlockCrossSessionInbound, Type: spec.KeyString, Allowed: Inbounds()},
		{Name: BlockRemoteControl, Type: spec.KeyBool},
		{Name: BlockChrome, Type: spec.KeyBool},
		{Name: BlockPlugins, Type: spec.KeyList},
	}
}

// CheckBlock is a finding for each key of block Claude can't take: a key it
// does not own, a value of another type, a word outside the allowed ones. A
// key or a word close to one it knows is told the nearest: "bypass" is
// told bypassPermissions.
func (c *Claude) CheckBlock(block map[string]any) []spec.BlockFinding {
	keys := c.OwnedKeys()
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.Name
	}
	out := spec.CheckOwned(keys, block)
	for i, f := range out {
		near := ""
		if j := slices.IndexFunc(keys, func(k spec.OwnedKey) bool { return k.Name == f.Key }); j < 0 {
			near = nearest.Name(f.Key, names)
		} else if s, ok := block[f.Key].(string); ok && len(keys[j].Allowed) > 0 {
			near = nearest.Name(s, keys[j].Allowed)
		}
		if near != "" {
			out[i].Expected += ". Did you mean " + near + "?"
		}
	}
	return out
}
