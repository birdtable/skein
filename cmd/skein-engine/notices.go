package main

// What the engine waits on in files, told by the operating system's notice
// (adapters/filenotice): its own program and the skein beside it, the
// events its hooks kept unsent, the files each fleet's roster was read from,
// and an ask for a profile of itself.

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/adapters/filenotice"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// programAgain is how soon a program's file that is not there is looked
	// for again, and how long the files are quiet before a new one is taken
	// for whole.
	programAgain = 2 * time.Second
	// programMost is the longest between two looks at the programs' files:
	// one stat of each.
	programMost = time.Minute
)

// notices is the paths one waiter watches: filenotice's, or noNotices.
type notices interface {
	Watch(path string) error
	Moved() <-chan struct{}
}

// noNotices is a system that gives none: its waiter looks on its own.
type noNotices struct{}

func (noNotices) Watch(string) error     { return nil }
func (noNotices) Moved() <-chan struct{} { return nil }

// watching is a waiter's notices until ctx ends, or none, said once with
// what then waits up to a minute.
func watching(ctx context.Context, say func(format string, a ...any), what string) notices {
	n, err := filenotice.New(ctx)
	if err != nil {
		say("the system gives no notice of a file that moved, so %s within a minute, not at once: %v", what, err)
		return noNotices{}
	}
	return n
}

// keepUnsent is process.Config's KeepUnsent: a file under state of the event
// as it was before its data was taken out for its row.
func keepUnsent(state string, p spec.EventPut) error {
	whole, err := unsent.Whole(p.Event, p.Payload)
	if err != nil {
		return err
	}
	_, err = unsent.Hold(state, whole)
	return err
}

// unsentMoved is process.Config's UnsentMoved: the folders unsent events are
// kept in under state, watched by n. One that can't be watched is said, once
// until why changes, and its events are taken in within a minute.
func unsentMoved(state string, n notices, say func(format string, a ...any)) func(fleets []string) <-chan struct{} {
	last := ""
	return func(fleets []string) <-chan struct{} {
		dirs, err := unsent.Folders(state, fleets)
		for _, dir := range dirs {
			if werr := n.Watch(dir); werr != nil && err == nil {
				err = werr
			}
		}
		why := ""
		if err != nil {
			why = err.Error()
		}
		if why != "" && why != last {
			say("an unsent events' folder can't be watched, so what is kept there is taken in within a minute, not at once: %s", why)
		}
		last = why
		return n.Moved()
	}
}

// fileMoves is cmd's FileMoves: the files and folders of one loop, watched
// until ctx ends. A path that is not there is told by its folder. Where the
// system gives no notice of one, the loop looks every poll, as it did before
// it was told, so nothing is lost and nothing is said.
func fileMoves(ctx context.Context) func(paths []string) <-chan struct{} {
	n, err := filenotice.New(ctx)
	if err != nil {
		return nil
	}
	return func(paths []string) <-chan struct{} {
		for _, p := range paths {
			err := n.Watch(p)
			if errors.Is(err, fs.ErrNotExist) {
				err = n.Watch(filepath.Dir(p))
			}
			if err != nil {
				return nil
			}
		}
		return n.Moved()
	}
}

// folderMoves is selfprofile.Serve's told: one folder, watched until ctx
// ends, nil where it is not there yet or the system gives no notice.
func folderMoves(ctx context.Context) func(dir string) <-chan struct{} {
	n, err := filenotice.New(ctx)
	if err != nil {
		return nil
	}
	return func(dir string) <-chan struct{} {
		if n.Watch(dir) != nil {
			return nil
		}
		return n.Moved()
	}
}
