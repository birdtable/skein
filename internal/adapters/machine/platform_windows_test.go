//go:build windows

package machine

import (
	"strings"
	"testing"
)

// #3461: on Windows the machine's memory, what is free of it, swap, boot and
// cores are read, and the pressure, which Windows does not keep, is said
// unread and left "", never a number.
//
// What it costs when this fails: the memory guard on Windows refuses every
// start for a figure it cannot read, or reads one made up.
func TestWindowsReadsMemoryAndSaysNoPressure(t *testing.T) {
	i := Read(t.TempDir())
	if i.RAM <= 0 || i.Available == nil || *i.Available <= 0 || *i.Available > i.RAM || i.Used == nil || i.Cores < 1 {
		t.Fatalf("the reading: %+v", i)
	}
	if i.Boot == nil {
		t.Errorf("no boot time: %v", i.Unread)
	}
	if i.Pressure != "" || !strings.Contains(strings.Join(i.Unread, "; "), "no memory pressure") {
		t.Errorf("pressure %q, unread %v: want none, and said", i.Pressure, i.Unread)
	}
	cores, total, unread := size()
	if cores < 1 || total != i.RAM || len(unread) > 0 {
		t.Errorf("size: %d cores, %d bytes, %v", cores, total, unread)
	}
}
