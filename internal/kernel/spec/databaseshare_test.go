package spec

import "testing"

// A default share fits its database's file: twice the file, never under the
// default, the floor, nor over MaxFittedDatabaseMemory; a file not made or
// not read leaves the default.
//
// What it costs when this fails: a fleet whose history passed the default
// fills it, and a send that reads the fleet's database can't wake its
// agent; or a database a person never bounded takes the machine's memory.
func TestADefaultShareFitsItsFile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		size, want int64
	}{
		{0, DefaultFleetDatabaseMemory},
		{-1, DefaultFleetDatabaseMemory},
		{20 << 20, DefaultFleetDatabaseMemory}, // twice is under the floor
		{48 << 20, DefaultFleetDatabaseMemory},
		{172 << 20, 344 << 20},
		{267 << 20, 534 << 20},
		{600 << 20, MaxFittedDatabaseMemory},
		{40 << 30, MaxFittedDatabaseMemory},
	} {
		got := FleetShare().Fit(c.size)
		if got.Memory != c.want || got.Threads != DefaultDatabaseThreads {
			t.Errorf("a file of %d MiB: %+v, want %d MiB and the default's threads", c.size>>20, got, c.want>>20)
		}
	}
	if got := MachineShare().Fit(30 << 20); got != MachineShare() {
		t.Errorf("the machine's share of a small file: %+v, want its default", got)
	}
}
