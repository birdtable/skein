package gitread

// A save ref is where a stand-down's work goes when the repo's pre-push
// gate guards its branches (G-520, #1912's save_ref): the agent pushes
// HEAD to it with its own git, its hooks on, so the gate sees the push and
// lets the ref through, and skein reads here whether it landed. skein
// pushes nothing to it: gitread reads (R8), and a push from skein's own
// git runs with every hook off, which is the gate bypass a save ref is
// there to make needless.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
)

// SaveTimeout bounds one read of a save ref on the remote.
const SaveTimeout = 15 * time.Second

// SavedAt is whether origin's ref, a full ref name such as
// refs/skein/save/builder-2, holds HEAD of the clone dir: true when
// ls-remote names ref at HEAD's commit, false when it names no such ref
// or another commit. An error is a read that could not be taken, never a
// false: a ref that is not a full name, a HEAD that does not read, a
// clone whose config names a program, or a remote that did not answer.
func SavedAt(ctx context.Context, dir, ref string) (bool, error) {
	if !strings.HasPrefix(ref, "refs/") {
		return false, fmt.Errorf("save ref %q is not a full ref name, refs/…", ref)
	}
	val, err := rev(ref)
	if err != nil {
		return false, fmt.Errorf("save ref %q: %w", ref, err)
	}
	head, err := read(ctx, SaveTimeout, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return false, fmt.Errorf("HEAD of %s: %w", dir, err)
	}
	if err := refuseProgramConfig(ctx, SaveTimeout, dir); err != nil {
		return false, err
	}
	v := gitrun.Verb{Name: "ls-remote", Args: append(words("ls-remote", "--", "origin"), gitrun.Slot(gitrun.Rev())),
		Max: maxRead, Writes: true, Transports: transports(), Login: true, Deadline: SaveTimeout}
	out, err := writeVerb(ctx, SaveTimeout, dir, v, loginEnv(ctx), val)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return false, fmt.Errorf("ls-remote of %s did not answer within %s", ref, SaveTimeout)
	}
	if err != nil {
		return false, gitErr("ls-remote", err)
	}
	return remoteAt(string(out), ref) == strings.TrimSpace(string(head)), nil
}

// remoteAt is the commit ls-remote's listing names for ref exactly, ""
// when it names none: ls-remote matches a pattern by its tail, so
// refs/skein/save/hub also lists refs/other/skein/save/hub.
func remoteAt(listing, ref string) string {
	for line := range strings.SplitSeq(listing, "\n") {
		sha, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && name == ref {
			return sha
		}
	}
	return ""
}
