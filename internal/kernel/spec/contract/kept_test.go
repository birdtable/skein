package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func TestKeptKeepsBothContracts(t *testing.T) {
	t.Parallel()
	SendLog(t, func(*testing.T) spec.SendLog { return &Kept{} })
	WaitRecord(t, func(*testing.T) spec.WaitRecord { return &Kept{} })
	MachineRoom(t, func(*testing.T) spec.MachineRoom { return &Kept{} })
	MachineAccounts(t, func(*testing.T) spec.MachineAccounts { return &Kept{} })
	DatabaseSizes(t, func(*testing.T) spec.DatabaseSizes { return &Kept{} })
	UpkeepSettingsRows(t, func(*testing.T) spec.UpkeepSettingsRows { return &Kept{} })
	JobHistory(t, func(*testing.T) spec.JobHistory { return &Kept{} })
	ShownAgents(t, func(*testing.T) spec.ShownAgents { return &Kept{} })
	Projects(t, func(*testing.T) spec.ProjectRows { return &Kept{} })
}
