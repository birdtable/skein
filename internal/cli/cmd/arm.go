package cmd

// A repo's hooks, armed in its main clone by the apply and read by doctor,
// check and status: lifecycle's arm, over the wired reads. The plan's arm
// step is loop's.

import (
	"context"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// printEach prints each of lines under the line above, after prefix, in
// role's colour: doctor's warnings, what it did not read, and its and
// check's hooks.
func printEach(role func(string) string, prefix string, lines []string) {
	for _, l := range lines {
		con.Info("%s", role(prefix+l))
	}
}

// hooksIn is doctor's hook reading for the roster at file: its clones whose
// pushes run none of its repo's hooks, naming their agents (red, exit 1 where
// everything read), and warn with the clones that run no pre-push at all,
// each said and never red; nothing where no roster loads.
func hooksIn(ctx context.Context, d paths.Dirs, file string, warn []string) (red, warns []string) {
	t := loadedRoster(d, file)
	if t == nil {
		return nil, warn
	}
	c := t.Formation.ClonesIn(d)
	return lifecycle.UnarmedWired(ctx, c), append(warn, lifecycle.NoPrePushWired(ctx, c)...)
}

// checkArmed is check's red for clones: each printed, and failed for
// any. A clone with no pre-push at all is printed as a warning.
func checkArmed(ctx context.Context, clones lifecycle.Clones) int {
	printEach(con.Attn, "hooks: ", lifecycle.NoPrePushWired(ctx, clones))
	red := lifecycle.UnarmedWired(ctx, clones)
	printEach(con.Bad, "hooks: ", red)
	return min(len(red), ending.Code(ending.Failed))
}
