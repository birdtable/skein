package spec

import "errors"

// ErrNotStepped is a database that was not stepped to the record's version:
// it could not be copied first, or its step failed. What says so says too
// where the database as it was is.
var ErrNotStepped = errors.New("the database was not stepped to this release's record version")
