package sentlog

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

func TestLogKeepsTheContract(t *testing.T) {
	t.Parallel()
	contract.SendLog(t, func(t *testing.T) spec.SendLog {
		t.Helper()
		return Log{Dirs: paths.Dirs{State: t.TempDir()}}
	})
}
