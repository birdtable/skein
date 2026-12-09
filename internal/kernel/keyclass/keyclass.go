// Package keyclass is the class of a key a config file holds that skein
// does not know (#1780): refused in the security class, since a guard
// ignored in silence is the dangerous failure (R9), and a warning anywhere
// else, read past, so a file written for a newer skein still reads in this
// one. The roster, machine.toml, the settings files and check read it.
package keyclass

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// Security are the config keys and tables whose unknown spelling is
// refused (#1780): a guard ignored in silence is the dangerous failure
// (R9). The roster's deny, mcp_deny, allow and scope, rules.* and
// protected_paths, and plugins_enabled, the allow-list of the plugins
// whose hooks and servers a session runs (#2635), and claude_ai_skills,
// which keeps the account's synced skills out of a session (#2656);
// machine.toml's locked, its [guards] and its [accounts] thresholds, and
// its [forge], whose share bounds each agent's calls of the forge (#3586),
// and its [launcher], the ssh launcher only the machine's owner chooses
// (#4422); the codex runtime's sandbox_mode and approval_policy; and the
// roster's [record] classes and retention, which say what content is kept. Every other
// unknown key is a warning, so a file written for a newer skein still
// reads in this one.
func Security() []string {
	return []string{"deny", "mcp_deny", "allow", "scope", "rules", "protected_paths", "plugins_enabled", "claude_ai_skills", "locked", "guards", "accounts", "forge", "launcher", "sandbox_mode", "approval_policy", "classes", "retention"}
}

// Refused is whether an unknown key is refused rather than warned: one of
// its path's parts is a security-class key or table, near, the known name
// nearest its last part where it is ("" for none), is one, or its last
// part is a near miss of one. "denny" is refused, near deny; "moddel",
// near model, is a warning.
func Refused(path []string, near string) bool {
	sec := Security()
	if slices.Contains(sec, near) || slices.ContainsFunc(path, func(p string) bool { return slices.Contains(sec, p) }) {
		return true
	}
	return len(path) > 0 && nearest.Name(path[len(path)-1], sec) != ""
}

// An Unknown is a key a file holds that skein does not know and warns of,
// at its line: Msg says the key, and the name it likely meant.
type Unknown struct {
	Line int
	Msg  string
	// Inert is a key skein knows that this version reads and nothing acts
	// on: Msg is Inert's warning.
	Inert bool
}
