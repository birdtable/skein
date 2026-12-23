package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ForgeOptions are the forge shim's: the forge program's own arguments,
// passed on as the agent gave them.
type ForgeOptions struct{ Args []string }

// Forge is the forge program as an agent runs it, through skein's shim on
// its PATH: the call is counted in the project's spool, then the
// real program runs with the agent's arguments, and its exit status is
// Forge's. A call skein cannot count, its folders unread among them, still
// runs (R9).
func Forge(o ForgeOptions) int {
	out, errOut := Console().Passthrough()
	who := forgecalls.Caller{Project: os.Getenv("SKEIN_PROJECT"), Agent: os.Getenv("SKEIN_AGENT")} //nolint:forbidigo // cli.config.3: nothing hands the surface its environment; the session's identity, as skein job reads it
	d, unread := FoldersOrUnread()
	if unread != "" && who.Agent != "" {
		_, _ = fmt.Fprintf(errOut, "skein: this call of the forge is not counted: %s unread\n", unread) //nolint:errcheck // a stderr that fails has no one to tell
		who = forgecalls.Caller{}
	}
	code, err := forgecalls.Run(context.Background(), forgecalls.Deps{Dirs: d, Events: engineEvents(d.State), CLI: spec.Wired.ForgeCLI(), Warn: errOut, Calls: forgecalls.Wired(d), Rule: forgecalls.RuleOf(thisMachineConfig(d)), Locker: RoomLocker, In: os.Stdin, Out: out}, who, o.Args) //nolint:forbidigo // the command has no context of its own, as status's read; go-proc forwards an interrupt to the program
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "skein: %v\n", err) //nolint:errcheck // a stderr that fails has no one to tell
	}
	return passed(code)
}
