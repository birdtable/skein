package claude

// The runtime port's permission call for Claude (11.5, 9.2). A hook binary
// that is missing or crashes lets the call through in Claude, so a closed
// guard is only as closed as its hook. Each protected path is written into
// the --settings file's permissions.deny as Edit, Write and a Bash deny of a
// redirect into it, which Claude holds with no hook at all, and the closed
// guards that still need the hook are named in CannotHold when it is not
// registered (R9).

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec/permission"
)

// denyKey is the settings file's list of denies, under permissions.
const denyKey = "deny"

// A Permit is the permission call for one launch: Protected the roster's
// protected paths, and Hook whether skein's hook is registered for it.
type Permit struct {
	Protected []string
	Hook      bool
}

// Permission is the grant for mode, allow and deny: --permission-mode when
// a mode is set, a settings file whose deny holds every protected path
// beside the agent's own, and CannotHold, every closed guard when the hook
// is not registered, the irreversible gate first, else what Claude lacks.
func (p Permit) Permission(mode string, allow, deny []string) (permission.Grant, error) {
	var g permission.Grant
	if mode != "" {
		g.Flags = []string{"--permission-mode", mode}
	}
	all := append([]string{}, deny...)
	for _, path := range p.Protected {
		all = append(all, ProtectedDeny(path)...)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // a redirect's > stays as written
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{
		"permissions": map[string]any{"allow": orEmpty(allow), denyKey: orEmpty(all)},
	}); err != nil {
		return permission.Grant{}, err
	}
	g.Settings = b.Bytes()
	if p.Hook {
		g.CannotHold = permission.CannotHold((*Claude)(nil).Caps())
	} else {
		g.CannotHold = permission.Closed()
	}
	return g, nil
}

// ProtectedDeny is path's three denies: Edit and Write of it, and a Bash
// line that redirects into it, its folder when path ends in a glob.
func ProtectedDeny(path string) []string {
	dir := strings.TrimRight(strings.TrimSuffix(path, "**"), "*")
	return []string{"Edit(" + path + ")", "Write(" + path + ")", "Bash(*>*" + dir + "*)"}
}
