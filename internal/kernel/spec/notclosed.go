package spec

import "errors"

// ErrNotClosed is a database whose close has not returned: its file may
// still be held, so it is neither opened nor replaced.
var ErrNotClosed = errors.New("the database's close has not returned")

// ErrNotReopened is a database whose file was closed while it was in use, to
// give memory back or to compact it, and did not open again. Nothing asked of
// it meanwhile ran, and a later request tries the opening again.
var ErrNotReopened = errors.New("the database did not open again after its file was closed")
