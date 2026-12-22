// Package filenotice says that a file or a folder moved, by the operating
// system's own notice, through fsnotify, this package being its one importer
// in skein: inotify on Linux, kqueue on macOS and FreeBSD (a file's own
// events, not fseventsd's), ReadDirectoryChangesW on Windows. A notice says
// look, never what happened, and one can be lost: a drive that sends none
// (a Windows one under WSL), a watch the system refused. So a caller reads
// what it waits on itself, and looks on its own once in a while too.
package filenotice

import (
	"context"

	"github.com/fsnotify/fsnotify"

	"github.com/birdtable/skein/internal/kernel/step"
)

// A Notices is the paths watched for one waiter.
type Notices struct {
	w     *fsnotify.Watcher
	moved chan struct{}
}

// New watches nothing yet, and stops watching when ctx ends.
func New(ctx context.Context) (*Notices, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	n := &Notices{w: w, moved: make(chan struct{}, 1)}
	step.Go(ctx, func() { n.fold(ctx) })
	return n, nil
}

// fold turns every event since the last look into one. An error is events
// the system dropped, so it says look as well.
func (n *Notices) fold(ctx context.Context) {
	defer func() { _ = n.w.Close() }() //nolint:errcheck // the watch is over; nothing is lost with it
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-n.w.Events:
			if !ok {
				return
			}
		case _, ok := <-n.w.Errors:
			if !ok {
				return
			}
		}
		select {
		case n.moved <- struct{}{}:
		default:
		}
	}
}

// Watch adds path, a file or a folder's own entries: watched already, it
// changes nothing. A file moved away or removed is watched no more, so its
// caller watches the path again once it looked. A folder is watched for
// what is put in it and taken out; on macOS each file in one is held open,
// so a large folder is no path for it.
func (n *Notices) Watch(path string) error { return n.w.Add(path) }

// Moved is told once for all that moved since it was last read.
func (n *Notices) Moved() <-chan struct{} { return n.moved }
