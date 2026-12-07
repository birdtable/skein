package doctor

import (
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Called is every outside call the record under d holds from since to now,
// and what of it could not be read.
func Called(d paths.Dirs, since, now time.Time) ([]spec.Edge, []string) {
	return spool.Called(d, since, now)
}
