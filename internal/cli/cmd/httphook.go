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
func httpHookWords(d paths.Dirs) string { return httphook.Words(d.State, httpHookPort(d)) }

// versionWait is the longest a start waits for the runtime to say its version.
const versionWait = 10 * time.Second

// runtimeVersion asks the runtime called name its version, when it is asked.
func runtimeVersion(name string) func() (string, error) {
	return func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), versionWait) //nolint:forbidigo // loop.Starter hands a start no context; this bounds its own
		defer cancel()
		info, err := spec.Wired.Runtime(name).Maker.Make(nil, nil, nil).Detect(ctx)
		return info.Version, err
	}
}
