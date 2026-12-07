package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// wakeable is declared, and then whether the caller may wake name: a send
// from an agent its woken_by leaves out is refused, a message to one that
// runs is not.
func wakeable(fl *crew, name string) int {
	if code := declared(fl, name); code != 0 {
		return code
	}
	running := func() bool {
		fl.read(context.Background()) //nolint:forbidigo // the command's own root, as send's other reads
		return fl.World.Observed[name].Held
	}
	if why := lifecycle.WokenByRefusal(fl.Roster.Source(), fl.Roster.Path(), caller(), name, running); why != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	return 0
}
