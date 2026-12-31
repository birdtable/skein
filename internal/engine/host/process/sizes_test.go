package process

import (
	"testing"
	"time"
)

// The sizes kept are read from the machine's database, and an engine with
// none open refuses the read.
//
// What it costs when this fails: doctor reads no growth where the machine's
// database is not open, and is not told why.
func TestTheSizesAreTheMachinesDatabases(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	if _, err := f.Sizes(); err == nil {
		t.Error("no machine's database: sizes read, want refused")
	}
	f.machine = &machineDB{}
	if read, err := f.Sizes(); err != nil || read == nil {
		t.Errorf("sizes %v (%v), want the machine's database", read, err)
	}
}
