package cmd

import (
	"errors"
	"os"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// TUI runs skein's terminal app full screen until q, in skein's look. Off a
// terminal there is nothing to draw on, and it refuses as a usage error.
func TUI() int {
	runningLine("")
	err := tui.Run(tui.New(widgets.LookFor(os.Getenv, ui.Theme(), true))) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment, and the look reads NO_COLOR alone
	switch {
	case errors.Is(err, tui.ErrNoTerminal):
		return ending.As(ending.Usage, ui.End(ui.Refused(err.Error())))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the terminal app stopped: %v", err))
	}
	return 0
}
