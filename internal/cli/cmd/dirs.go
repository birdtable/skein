package cmd

// skein's folders, read once a run: cmd/skein wires the one read of
// the process, and a command or a hook calls it at its start, once, and
// hands the Dirs it gets down by parameter. Nothing below that start calls
// ReadDirs again.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ReadDirs reads skein's folders from the process the command runs in:
// cmd/skein's readDirs, wired as GitRead is. nil reads nothing.
var ReadDirs func() (paths.Dirs, error)

// ReadDirsIn is ReadDirs from the environment getenv reads, a Command's that
// carries its caller's; nil leaves such a Command its worker's folders.
var ReadDirsIn func(getenv func(string) string) (paths.Dirs, error) //nolint:gochecknoglobals // the binary's wiring, as ReadDirs

type foldersKey struct{}

// withFolders is ctx carrying d, the folders the worker read for the Command
// that runs under it.
func withFolders(ctx context.Context, d paths.Dirs) context.Context {
	return context.WithValue(ctx, foldersKey{}, d)
}

// foldersOr is the folders of the work ctx carries: its Command's, read once
// by the worker (withFolders), else those of the environment it carries, else
// ReadDirs'. Work that carries neither in a process of several fleets is
// environ.ErrNotCarried: the process's folders are no fleet's. It says
// nothing: a failure is its error.
func foldersOr(ctx context.Context) (paths.Dirs, error) {
	if d, ok := ctx.Value(foldersKey{}).(paths.Dirs); ok {
		return d, nil
	}
	e, err := environ.From(ctx)
	switch {
	case err != nil:
		return paths.Dirs{}, err
	case e.Carried() && ReadDirsIn != nil:
		return ReadDirsIn(e.Get)
	case e.Carried() || ReadDirs == nil:
		return paths.Dirs{}, errors.New("nothing reads them in this build")
	}
	return ReadDirs()
}

// ReadFolders is ReadDirs' Dirs, called once at a command's start: what it could
// not read is printed, and code is the exit it takes.
func ReadFolders() (paths.Dirs, int) {
	return readFolders(context.Background()) //nolint:forbidigo // a command a person runs, which carries no Command's folders
}

// readFolders is ReadFolders for the work ctx carries (foldersOr).
func readFolders(ctx context.Context) (paths.Dirs, int) {
	d, err := foldersOr(ctx)
	if err != nil {
		return paths.Dirs{}, ending.As(ending.Failed, ui.Die("could not read skein's folders: %v", err))
	}
	return d, 0
}

// startFleet is a command's start on the project at file: its folders read
// once, then openFleet, for the caller ctx carries (askedBy). A failure has
// been printed, and code says how.
func startFleet(ctx context.Context, file string) (*crew, int) {
	d, code := readFolders(ctx)
	if code != 0 {
		return nil, code
	}
	fl, code := openFleetIn(ctx, d, file)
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
	d, err := foldersOr(context.Background()) //nolint:forbidigo // as ReadFolders': the run's own, refused in a process of several fleets
	if err != nil {
		return paths.Dirs{}, "skein's folders: " + err.Error()
	}
	return d, ""
}
