package factfeed

import (
	"context"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
)

// Whole is whether a fleet's record holds all of the file, to its size: a
// Resume of it would read nothing on. It asks only where the file is held,
// not for its rows, so a feeder just started asks it of a file before it
// asks for a Resume.
func (f *Feeder) Whole(ctx context.Context, id transcriptfact.FileID) (bool, error) {
	at, ok, err := f.Where(ctx, id)
	return ok && at == id.Size, err
}

// Where is how far the record holds the file with the state to read on, false with none or a note waiting.
func (f *Feeder) Where(ctx context.Context, id transcriptfact.FileID) (int64, bool, error) {
	held, ok, err := f.held(ctx, id, f.o.Read.WhereOnly())
	return held.Offset, ok, err
}
