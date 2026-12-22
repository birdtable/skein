package spec

import "errors"

// ErrNotClosed is a database whose close has not returned: its file may
// still be held, so it is neither opened nor replaced.
var ErrNotClosed = errors.New("the database's close has not returned")
