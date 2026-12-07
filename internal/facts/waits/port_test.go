package waits

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestRecordKeepsTheContract(t *testing.T) {
	t.Parallel()
	contract.WaitRecord(t, func(t *testing.T) spec.WaitRecord {
		t.Helper()
		return Record{Dirs: paths.Dirs{State: isolate.TempDir(t)}}
	})
}
