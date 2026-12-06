package index

import (
	"database/sql"
	"testing"
	"time"
)

// Raw is a plain connection to the index's file, for the external tests'
// checks beneath the API.
func Raw(t *testing.T, dir string) *sql.DB { return raw(t, dir) }

// TestReadTimeout is the read deadline the external tests give an index:
// ReadTimeout, and twenty times it under the race detector, which runs
// the driver some 40 times slower (#363: a long session's Past took 1.7 s
// of its 2 s there).
var TestReadTimeout = func() time.Duration {
	if raceOn {
		return 20 * ReadTimeout
	}
	return ReadTimeout
}()
