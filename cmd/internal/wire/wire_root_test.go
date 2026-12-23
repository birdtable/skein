package wire

import (
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/cli/cmd"
)

// The binary's R6 check reads this process's own rights through the process
// table's adapter: the wiring sets cmd.Root to proc.Elevated.
//
// What it costs when this fails: cmd.Root keeps its default, which never
// reads root, and `sudo skein fleet start --apply` starts a fleet root owns.
func TestTheBinaryReadsRootThroughTheProcessTable(t *testing.T) {
	t.Parallel()
	if reflect.ValueOf(cmd.Root).Pointer() != reflect.ValueOf(proc.Elevated).Pointer() {
		t.Error("cmd.Root is not proc.Elevated: R6 never reads root")
	}
}

// A worker's rounds read the process's own CPU time through the process
// table's adapter: the wiring sets cmd.OwnCPU to proc.OwnCPU.
//
// What it costs when this fails: cmd.OwnCPU stays nil, and every round's
// CPU reads unread in skein engine --json.
func TestTheBinaryReadsARoundsCPUThroughTheProcessTable(t *testing.T) {
	t.Parallel()
	if cmd.OwnCPU == nil || reflect.ValueOf(cmd.OwnCPU).Pointer() != reflect.ValueOf(proc.OwnCPU).Pointer() {
		t.Error("cmd.OwnCPU is not proc.OwnCPU: a round's CPU is never read")
	}
}
