package cmd

// The view's launchd agent, from before the Engine served Skein Web:
// launchd listened on view_addr and started skein view --all when first
// asked. setup takes it away, so the Engine's Skein Web takes the address.

import (
	"cmp"
	"context"
	"slices"

	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// viewLabel is the view's launchd agent, one per machine.
const viewLabel = "dev.skein.view"

// retireViewUnit is setup's first line: the view's launchd agent, loaded
// or its plist still there, booted out and its plist removed, since the
// Engine serves Skein Web on the address it held. Nothing where there is
// none, and nothing off macOS. A failure is said here, and the count
// returned.
func retireViewUnit(ctx context.Context) int {
	if !launchdHere || systemdHere { // a socket agent was launchd's
		return 0
	}
	l := launchd()
	path, err := l.UnitFile(viewLabel)
	if err != nil {
		con.Info("%s", con.Attn("could not tell where "+viewLabel+"'s plist is: "+err.Error()))
		return 1
	}
	job, err := l.State(ctx, viewLabel)
	units, uerr := l.Units()
	if err = cmp.Or(err, uerr); err != nil {
		con.Info("%s", con.Attn("could not read whether "+viewLabel+" is loaded or its plist there: "+err.Error()))
		return 1
	}
	if !job.Installed && !slices.Contains(units, viewLabel) {
		return 0
	}
	con.Change("remove %s  the Engine serves Skein Web on the view's address now", ui.Name(path))
	if con.DryRun() {
		return 0
	}
	if err := l.Remove(ctx, viewLabel); err != nil {
		con.Info("%s", con.Attn("could not remove "+viewLabel+": "+err.Error()))
		return 1
	}
	return 0
}
