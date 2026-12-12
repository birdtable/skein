package cmd

// A repo's hooks, armed in its main clone by the apply and read by doctor,
// check and status: lifecycle's arm, over the reads and the armer
// cmd/skein wires into spec.Wired: gitread's and hatch's. No reads arms and
// reads nothing. The plan's arm step is loop's.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// armClone is the apply's arm of a's clone.
func armClone(ctx context.Context, a workspace.Arm) error {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return errors.New("this build arms no hooks")
	}
	return lifecycle.ArmNow(ctx, reads, armer, a)
}

// unarmedOf is each clone of clones whose pushes run none of its repo's
// hooks, naming its agents, for doctor and check.
func unarmedOf(ctx context.Context, clones func(func(agent, repo, main, hooks string) bool)) []string {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return nil
	}
	return lifecycle.Unarmed(ctx, reads, armer, clones)
}

// pointsOff is status's cheap reading of clones, nothing run.
func pointsOff(ctx context.Context, clones func(func(agent, repo, main, hooks string) bool)) []string {
	if reads, _ := spec.Wired.Arming(); reads != nil {
		return lifecycle.PointsOff(ctx, reads, clones)
	}
	return nil
}

// printEach prints each of lines under the line above, after prefix, in
// role's colour: doctor's warnings, what it did not read, and its and
// check's hooks.
func printEach(role func(string) string, prefix string, lines []string) {
	for _, l := range lines {
		con.Info("%s", role(prefix+l))
	}
}

// armedIn is doctor's red for the roster at file: each clone whose pushes
// run none of its repo's hooks, naming its agents; nothing where no roster
// loads. It is exit 1 where everything read.
func armedIn(ctx context.Context, d paths.Dirs, file string) []string {
	if t := loadedRoster(d, file); t != nil {
		return unarmedOf(ctx, t.Formation.ClonesIn(d))
	}
	return nil
}

// noPrePushOf is each clone of clones whose pushes run no pre-push at all:
// said by doctor and check as warnings, never red.
func noPrePushOf(ctx context.Context, clones func(func(agent, repo, main, hooks string) bool)) []string {
	if reads, _ := spec.Wired.Arming(); reads != nil {
		return lifecycle.NoPrePush(ctx, reads, clones)
	}
	return nil
}

// noPrePushIn is doctor's warnings for the roster at file; none where no roster loads.
func noPrePushIn(ctx context.Context, d paths.Dirs, file string) []string {
	if t := loadedRoster(d, file); t != nil {
		return noPrePushOf(ctx, t.Formation.ClonesIn(d))
	}
	return nil
}

// checkArmed is check's red for clones: each printed, and failed for
// any. A clone with no pre-push at all is printed as a warning.
func checkArmed(ctx context.Context, clones func(func(agent, repo, main, hooks string) bool)) int {
	printEach(con.Attn, "hooks: ", noPrePushOf(ctx, clones))
	red := unarmedOf(ctx, clones)
	printEach(con.Bad, "hooks: ", red)
	return min(len(red), ending.Code(ending.Failed))
}
