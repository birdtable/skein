package cmd

import (
	"errors"
	"os"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// noColour is the environment the app's look reads, NO_COLOR alone, which
// --no-color sets for the one run.
func noColour(name string) string {
	if ui.Run.NoColour {
		return "1"
	}
	return os.Getenv(name) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment, and the look reads NO_COLOR alone
}

// TUI runs skein's terminal app full screen until q, in skein's look. Off a
// terminal there is nothing to draw on, and it refuses as a usage error.
func TUI() int {
	err := tui.Run(opening(tui.New(widgets.LookFor(noColour, ui.Theme(), true))))
	switch {
	case errors.Is(err, tui.ErrNoTerminal):
		return ending.As(ending.Usage, ui.End(ui.Refused(err.Error())))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the terminal app stopped: %v", err))
	}
	return 0
}
