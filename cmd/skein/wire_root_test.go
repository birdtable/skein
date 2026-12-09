package main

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
// reads root, and `sudo skein up --apply` starts a fleet root owns.
func TestTheBinaryReadsRootThroughTheProcessTable(t *testing.T) {
	t.Parallel()
	if reflect.ValueOf(cmd.Root).Pointer() != reflect.ValueOf(proc.Elevated).Pointer() {
		t.Error("cmd.Root is not proc.Elevated: R6 never reads root")
	}
}
