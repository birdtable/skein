package lifecycle

// The hook reads and armer this build wired into spec.Wired, handed to the
// arm's functions: what the commands call, so none of them names the wiring.
// A build that wired none arms nothing and reads nothing.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// Clones is the roster's clones, handed to each visitor: the agent, its
// repo, its main clone and the hooks setting.
type Clones = func(func(agent, repo, main, hooks string) bool)

// ArmWired is the apply's arm of a's clone.
func ArmWired(ctx context.Context, a workspace.Arm) error {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return errors.New("this build arms no hooks")
	}
	return ArmNow(ctx, reads, armer, a)
}

// UnarmedWired is Unarmed over the wired reads.
func UnarmedWired(ctx context.Context, clones Clones) []string {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return nil
	}
	return Unarmed(ctx, reads, armer, clones)
}

// PointsOffWired is PointsOff over the wired reads: status's cheap reading.
func PointsOffWired(ctx context.Context, clones Clones) []string {
	if reads, _ := spec.Wired.Arming(); reads != nil {
		return PointsOff(ctx, reads, clones)
	}
	return nil
}

// NoPrePushWired is NoPrePush over the wired reads.
func NoPrePushWired(ctx context.Context, clones Clones) []string {
	if reads, _ := spec.Wired.Arming(); reads != nil {
		return NoPrePush(ctx, reads, clones)
	}
	return nil
}
