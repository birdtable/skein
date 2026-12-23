package cmd

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// downRefused is the end of a down that could not read the Engine's list
// with err: none when it read it. An Engine that is not up, where no unit
// would run it (when unitOnly), has nothing handed to it, and any other
// failure says why the list was not read.
func downRefused(ctx context.Context, project string, err error, unitOnly bool) (int, bool) {
	switch {
	case err == nil:
		return 0, false
	case errors.Is(err, spec.ErrEngineDown) && unitOnly && !unitInstalled(ctx):
		return ui.End(ui.Done(project + " is not handed to the Engine: there is no " + unitWord() + " to run it")), true
	}
	return because(engineCause(err), ending.As(ending.Failed, ui.Die("%s", engine.DownRefusal(err)))), true
}
