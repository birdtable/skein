package cmd

// skein's folders, read once a run: cmd/skein wires the one read of
// the process, and a command or a hook calls it at its start, once, and
// hands the Dirs it gets down by parameter. Nothing below that start calls
// ReadDirs again.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ReadDirs reads skein's folders from the process the command runs in:
// cmd/skein's readDirs, wired as GitRead is. nil reads nothing.
var ReadDirs func() (paths.Dirs, error)

// ReadFolders is ReadDirs' Dirs, called once at a command's start: what it could
// not read is printed, and code is the exit it takes.
func ReadFolders() (paths.Dirs, int) {
	if ReadDirs == nil {
		return paths.Dirs{}, ending.As(ending.Failed, ui.Die("could not read skein's folders: nothing reads them in this build"))
	}
	d, err := ReadDirs()
	if err != nil {
		return paths.Dirs{}, ending.As(ending.Failed, ui.Die("could not read skein's folders: %v", err))
	}
	return d, 0
}

// startFleet is a command's start on the project at file: its folders read
// once, then openFleet, for the caller ctx carries (askedBy). A failure has
// been printed, and code says how.
func startFleet(ctx context.Context, file string) (*crew, int) {
	d, code := ReadFolders()
	if code != 0 {
		return nil, code
	}
	fl, code := openFleet(d, file) //nolint:contextcheck // the registry bounds its own wait on the Engine
	return askedBy(ctx, fl), code
}

// askedBy is fl, nil for none, run for the caller of the Command ctx
// carries; with none it stays this process's own.
func askedBy(ctx context.Context, fl *crew) *crew {
	if fl != nil && commandOf(ctx) != nil {
		fl.By = callerOf(ctx)
	}
	return fl
}

// FoldersOrUnread is ReadDirs' Dirs for a run that goes on past what it can't
// read, as doctor and a hook do: unread says what could not be read, and the
// zero Dirs it gives refuses each store by name (R9).
func FoldersOrUnread() (d paths.Dirs, unread string) {
	if ReadDirs == nil {
		return paths.Dirs{}, "skein's folders: nothing reads them in this build"
	}
	d, err := ReadDirs()
	if err != nil {
		return paths.Dirs{}, "skein's folders: " + err.Error()
	}
	return d, ""
}
