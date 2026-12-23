package cmd

// skein engine profile: the running Engine writes what it spends its CPU on
// and what it allocates to files of its state folder, with no restart. An
// agent may ask as a person does: it changes nothing of the Engine's run, and
// starts nothing.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// profileSpan is how long the Engine is watched: a round of every fleet at
// the least, and some hooks.
const profileSpan = 30 * time.Second

// EngineProfiles is the ask for the Engine's profile and the wait for it,
// which cmd/skein wires.
type EngineProfiles struct {
	// Ask asks the Engine of state, and is the folder the profile will be in.
	Ask func(state string, span time.Duration, now time.Time) (string, error)
	// Wait returns once the profile in dir is whole, or why it won't be.
	Wait func(ctx context.Context, state, dir string, span time.Duration) error
	// Busy is what Wait's error is where the Engine writes another's profile.
	Busy error
	// The files in the folder: the CPU's, and the allocations before and after.
	CPU, Before, After string
}

// EngineProfiler is the binary's EngineProfiles.
var EngineProfiler EngineProfiles //nolint:gochecknoglobals // wired by cmd/skein

// EngineProfile has the running Engine write a profile of itself, and prints
// where it is and how it is read.
func EngineProfile(ctx context.Context, d paths.Dirs) int {
	p := EngineProfiler
	switch {
	case p.Ask == nil || p.Wait == nil || d.State == "":
		return ending.As(ending.Failed, ui.Die("this skein can't ask the Engine for a profile: it has no way to ask, or no state folder"))
	case con.DryRun():
		return ui.End(ui.Done(fmt.Sprintf("would have the Engine write a profile of itself over %s", profileSpan)))
	}
	dir, err := p.Ask(d.State, profileSpan, time.Now())
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine was not asked for a profile: %v", err))
	}
	con.Info("%s", fmt.Sprintf("the Engine is watched for %s", profileSpan))
	err = p.Wait(ctx, d.State, dir, profileSpan)
	switch {
	case p.Busy != nil && errors.Is(err, p.Busy):
		return ending.As(ending.Refused, ui.End(ui.Refused("no profile was written: "+err.Error())))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the Engine wrote no whole profile in %s: %v", dir, err))
	}
	con.Log("%s", "CPU:         go tool pprof -top "+quoted(filepath.Join(dir, p.CPU)))
	con.Log("%s", "allocations: go tool pprof -top -sample_index=alloc_space -base "+quoted(filepath.Join(dir, p.Before))+" "+quoted(filepath.Join(dir, p.After)))
	return ui.End(ui.Done("the Engine's profile is in " + dir))
}

// quoted is path as a shell takes it whole.
func quoted(path string) string { return `"` + path + `"` }
