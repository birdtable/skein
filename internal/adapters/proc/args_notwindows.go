//go:build !windows

package proc

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// windowsArgs is read on Windows alone, where Args calls it.
func windowsArgs(context.Context, string) ([]spec.ProcArgs, error) {
	return nil, errors.New("the Windows command lines are read on Windows alone")
}
