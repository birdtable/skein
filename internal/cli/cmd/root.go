package cmd

// R6: skein never runs as root.

import (
	"os"

	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Root is whether this run is root or elevated, as cmd/skein wires it.
var Root = func() bool { return false } //nolint:gochecknoglobals // cmd/skein wires it, and a test sets its own

// rootReason is what R6's refusal says, to a person and to a session.
const rootReason = "skein never runs as root (R6): it holds no credential and signs nobody in, and a fleet run as root writes its state, its plugin and its worktrees where your own account cannot use them. Run it as yourself, without sudo"

// RefuseRoot is R6 for every command but the hook: refused, with why, as
// root, and 0 otherwise.
func RefuseRoot() int {
	if !Root() {
		return 0
	}
	return ending.As(ending.Refused, ui.Die("%s", rootReason))
}

// hookAsRoot is the hook as root: a closed guard in a session skein
// started denies, as it denies whatever it could not read (R9), and the
// recording entry does nothing and exits 0, as a hook that only records does
// whatever went wrong. A session skein did not start is left alone (R2).
func hookAsRoot(guard string) int {
	if guard == "" || !hook.EnvFrom(os.Getenv).Skein() {
		return 0
	}
	out := briefOut
	if out == nil {
		out = os.Stdout
	}
	return hook.DenyTo(hook.EncodeDeny, out, os.Stderr, "skein: "+rootReason)
}
