package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func TestKeptKeepsBothContracts(t *testing.T) {
	t.Parallel()
	SendLog(t, func(*testing.T) spec.SendLog { return &Kept{} })
	WaitRecord(t, func(*testing.T) spec.WaitRecord { return &Kept{} })
	ProbeRecord(t, func(*testing.T) spec.ProbeRecord { return &Kept{} })
	MachineRoom(t, func(*testing.T) spec.MachineRoom { return &Kept{} })
	DatabaseSizes(t, func(*testing.T) spec.DatabaseSizes { return &Kept{} })
	JobHistory(t, func(*testing.T) spec.JobHistory { return &Kept{} })
	Projects(t, func(*testing.T) spec.ProjectRows { return &Kept{} })
}
