package lifecycle

// hatch's answers kept per commit. Whether a clone is armed changes
// when origin's default branch moves (hatch compares the clone's pin with the
// branch's) or when skein arms it, and the Engine's worker asks every round:
// each ask ran hatch, through go tool where the clone pins it, so a fleet with
// nothing running spent a fifth of a core linking hatch. KeepArmed asks hatch
// once per clone, hooks folder, ref and the commit the ref is at, read in the
// one git call that names the default branch. Where git runs hooks from is
// read live each round all the same (ArmStep's PointsArmed). A person who
// unarms a clone by hand is read at the next move of the branch, and doctor,
// a process of its own, reads hatch every time.

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// KeepArmed is armer with each answer kept until the commit its ref is at
// moves, the commit read through reads. A refusal is kept as an answer; so is
// an arm that failed, which Armed then gives as its error, so a round warns
// and plans no arm until the branch moves. Not kept: a missing hatch, a read
// the caller gave up on, and a ref that is not origin's default branch.
func KeepArmed(armer spec.HookArmer, reads spec.HookReads) spec.HookArmer {
	return &keptArmer{armer: armer, reads: func() spec.HookReads { return reads }, seen: map[armedKey]armedSeen{}}
}

// KeepArmedWired is KeepArmed over the hook reads spec.Wired holds at each
// call, so the binary wires hatch's file and git's apart.
func KeepArmedWired(armer spec.HookArmer) spec.HookArmer {
	return &keptArmer{armer: armer, reads: func() spec.HookReads { r, _ := spec.Wired.Arming(); return r }, seen: map[armedKey]armedSeen{}}
}

type keptArmer struct {
	armer spec.HookArmer
	reads func() spec.HookReads
	mu    sync.Mutex
	seen  map[armedKey]armedSeen
}

// armedKey is what an answer is about; at, the commit, is in armedSeen, so a
// moved branch replaces its clone's answer and the map grows with the clones.
type armedKey struct{ dir, folder, from string }

// armedSeen is hatch's answer at commit at.
type armedSeen struct {
	at  string
	ok  bool
	why string
	err error
}

// Armed is the kept answer at from's commit, hatch's where none is kept.
func (k *keptArmer) Armed(ctx context.Context, dir, folder, from string) (bool, string, error) {
	key := armedKey{dir, folder, from}
	at := k.at(ctx, dir, from)
	if s, ok := k.kept(key, at); ok {
		return s.ok, s.why, s.err
	}
	ok, why, err := k.armer.Armed(ctx, dir, folder, from)
	if keepable(ctx, at, err) {
		k.keep(key, armedSeen{at: at, ok: ok, why: why, err: err})
	}
	return ok, why, err
}

// Arm arms through armer and keeps what came of it: armed, or why arming
// failed, until from moves.
func (k *keptArmer) Arm(ctx context.Context, dir, folder, from string) error {
	at := k.at(ctx, dir, from)
	err := k.armer.Arm(ctx, dir, folder, from)
	if !keepable(ctx, at, err) {
		return err
	}
	s := armedSeen{at: at, ok: err == nil}
	if err != nil {
		s.err = fmt.Errorf("arming them at %s failed, and skein arms them again once %s moves: %w", short(at), from, err)
	}
	k.keep(armedKey{dir, folder, from}, s)
	return err
}

// at is the commit from is at in dir, "" where from is not origin's default
// branch or it could not be read: nothing is kept for "".
func (k *keptArmer) at(ctx context.Context, dir, from string) string {
	r := k.reads()
	if r == nil {
		return ""
	}
	name, at, err := r.Default(ctx, dir)
	if err != nil || name == "" || "refs/remotes/"+name != from {
		return ""
	}
	return at
}

func (k *keptArmer) kept(key armedKey, at string) (armedSeen, bool) {
	if at == "" {
		return armedSeen{}, false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	s, ok := k.seen[key]
	return s, ok && s.at == at
}

func (k *keptArmer) keep(key armedKey, s armedSeen) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.seen[key] = s
}

// keepable is whether an answer at commit at holds until the commit moves:
// not where no commit was read, hatch is not there to ask, or the caller gave
// up on the read or it ran out of time, each asked again.
func keepable(ctx context.Context, at string, err error) bool {
	return at != "" && ctx.Err() == nil && !errors.Is(err, spec.ErrNoArmer) &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// short is a commit's first seven characters, as git shows it.
func short(at string) string { return at[:min(len(at), 7)] }
