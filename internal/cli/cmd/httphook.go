package cmd

// The http hook, as the commands read it: [engine] http_hook in machine.toml
// and what app/httphook makes of it.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/httphook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// httpHookPort is the port machine.toml names for the http hook, 0 for none
// or where it can't be read, which leaves the option off.
func httpHookPort(d paths.Dirs) int {
	c, err := thisMachineConfig(d)
	if err != nil {
		return 0
	}
	return c.Engine.HTTPHookPort()
}

// httpHookWords is how the http hook stands on this machine.
func httpHookWords(ctx context.Context, d paths.Dirs) string {
	return httphook.Words(d.State, httpHookPort(d), func() (int, error) { return engineAnswering(ctx, d) })
}

// EngineAnswering is the process id of the Engine that answers in a state
// folder, shown to be the Engine's, as the binary wires it; nil in a build
// with no door, where none answers.
var EngineAnswering func(ctx context.Context, state string) (int, error) //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// answeringWait is the longest the Engine is waited for to say it is up.
const answeringWait = 2 * time.Second

// engineAnswering is which process d's Engine is.
func engineAnswering(ctx context.Context, d paths.Dirs) (int, error) {
	if EngineAnswering == nil {
		return 0, spec.ErrEngineDown
	}
	ctx, cancel := context.WithTimeout(ctx, answeringWait)
	defer cancel()
	return EngineAnswering(ctx, d.State)
}

// startsEngine is engineAnswering for a start of d's, when it is asked.
func startsEngine(d paths.Dirs) httphook.Engine {
	return func() (int, error) {
		ctx, cancel := waitAtMost(answeringWait)
		defer cancel()
		return engineAnswering(ctx, d)
	}
}

// waitAtMost is a context of its own that ends after wait.
func waitAtMost(wait time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), wait) //nolint:forbidigo // loop.Starter hands a start no context; this bounds its own
}

// versionWait is the longest a start waits for the runtime to say its version.
const versionWait = 10 * time.Second

// runtimeVersion asks the runtime called name its version, when it is asked.
func runtimeVersion(name string) func() (string, error) {
	return func() (string, error) {
		ctx, cancel := waitAtMost(versionWait)
		defer cancel()
		info, err := spec.Wired.Runtime(name).Maker.Make(nil, nil, nil).Detect(ctx)
		return info.Version, err
	}
}
