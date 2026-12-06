package read

// The index as a command opens and fills it, through the wired transcript
// reader, so the command names neither the runtime nor its parser.

import (
	"context"

	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// OpenIndexAt is a command's one connection to the index in dir, opened for
// the wired reader's format.
func OpenIndexAt(ctx context.Context, dir string) (*index.Index, error) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return nil, err
	}
	return index.Open(ctx, dir, index.Options{Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()})
}

// Feed reads paths into store, each through a cache of its own, so a rebuild
// holds one transcript at a time, and is how many could not be read and the
// bytes parsed. With no reader wired none could.
func Feed(store spec.TranscriptStore, paths []string) (unread int, parsed int64) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return len(paths), 0
	}
	for _, p := range paths {
		c := rd.NewCache(store)
		if _, err := c.Read(p); err != nil {
			unread++
		}
		parsed += c.Parsed()
	}
	return unread, parsed
}
