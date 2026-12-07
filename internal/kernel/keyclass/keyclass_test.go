package keyclass

import (
	"slices"
	"testing"
)

// An unknown key is refused when its path runs through the security class,
// when the name nearest it is in the class, or when it is a near miss of
// one; every other unknown key is a warning (#1780).
//
// What it costs when this fails: a typo in deny leaves an agent's denies
// off with a warning, or a typo in model stops a start as hard as one in
// deny.
func TestOnlyTheSecurityClassIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		path    []string
		near    string
		refused bool
	}{
		{[]string{"denny"}, "deny", true},
		{[]string{"denny"}, "", true}, // a near miss, where nothing near is offered
		{[]string{"defaults", "alow"}, "allow", true},
		{[]string{"rules", "irreversible", "tagz"}, "tags", true},
		{[]string{"guards", "account_reserv"}, "account_reserve", true},
		{[]string{"accounts", "threshold"}, "", true},
		{[]string{"lockd"}, "", true},
		{[]string{"runtime", "codex", "sandbox_mod"}, "", true},
		{[]string{"runtime", "codex", "approval_polcy"}, "approval_policy", true},
		{[]string{"runtime", "claude", "plugin_enabled"}, "plugins_enabled", true},
		{[]string{"defaults", "plugins_enabeld"}, "", true},
		{[]string{"runtime", "claude", "claude_ai_skill"}, "claude_ai_skills", true},
		{[]string{"moddel"}, "model", false},
		{[]string{"capp"}, "cap", false},
		{[]string{"teams", "core", "laed"}, "lead", false},
		{[]string{"runtime", "claude", "remote_contrl"}, "remote_control", false},
		{[]string{"widgets"}, "", false},
		{nil, "", false},
	} {
		if got := Refused(c.path, c.near); got != c.refused {
			t.Errorf("Refused(%q, %q) = %v, want %v", c.path, c.near, got, c.refused)
		}
	}
}

// The class is the ticket's list, each name once: the roster's, the
// machine's and the codex runtime's, plugins_enabled (#2635),
// claude_ai_skills (#2656), and machine.toml's [forge] (#3586) and
// [launcher] (#4422), and the roster's [record] classes and retention.
func TestTheSecurityClassIsTheTicketsList(t *testing.T) {
	t.Parallel()
	want := []string{"accounts", "allow", "approval_policy", "classes", "claude_ai_skills", "deny", "forge", "guards", "launcher", "locked", "mcp_deny", "plugins_enabled", "protected_paths", "retention", "rules", "sandbox_mode", "scope"}
	got := slices.Sorted(slices.Values(Security()))
	if !slices.Equal(got, want) {
		t.Errorf("Security() = %q, want %q", got, want)
	}
}

// The ssh launcher's table in machine.toml is in the locked class (#4422):
// a misspelling under [launcher], or of launcher itself, is refused rather
// than read past, so the machine never runs on a launcher its owner did not
// spell. internal/machine's test of the same name holds the rest of the rule.
//
// What it costs when this fails: machine.toml's [launcher] hots = "box" is
// a warning, and the ssh launcher reaches no host, or a default nobody wrote.
func TestSSHIsChosenByTheMachineOnly(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		path []string
		near string
	}{
		{[]string{"launcher", "hots"}, "host"},
		{[]string{"launchr"}, ""},
	} {
		if !Refused(c.path, c.near) {
			t.Errorf("Refused(%q, %q) is false: [launcher] is locked, and its misspelling is refused", c.path, c.near)
		}
	}
}
