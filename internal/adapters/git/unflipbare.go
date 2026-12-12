package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// UnflipBare sets core.bare back to false in clone's own config, as git
// config --local core.bare false does and nothing more, for a fleet clone
// that has a work tree and was written bare by a repo's own hook or test
// (gitread.BareWithWorkTree). The caller has read that just before. It
// never runs while another git holds lock, the clone's config.lock: it
// tries once, and a lock that is there, or that git meets, is
// workspace.ErrLocked, left as it is for a later round. It never removes
// the lock and never waits for it.
func (w Writer) UnflipBare(ctx context.Context, clone, lock string) error {
	argv, err := UnflipBareArgv(clone)
	if err != nil {
		return err
	}
	if lockHeld(lock) {
		return fmt.Errorf("another git holds %s: %w", lock, workspace.ErrLocked)
	}
	var runErr error
	if w.Run != nil {
		_, runErr = w.Run(ctx, argv)
	} else {
		runErr = unflipBare(ctx, clone)
	}
	if runErr != nil && strings.Contains(runErr.Error(), "config.lock") {
		return fmt.Errorf("another git holds %s: %w", lock, workspace.ErrLocked)
	}
	return runErr
}

// UnflipBareArgv is the git command line that sets clone's core.bare to
// false, with the repository's hooks off.
func UnflipBareArgv(clone string) ([]string, error) {
	if clone == "" || strings.HasPrefix(clone, "-") {
		return nil, fmt.Errorf("%q is not a clone's folder", clone)
	}
	return append(hooksOff(), "-C", clone, "config", "--local", "core.bare", "false"), nil
}

// unflipBare runs UnflipBareArgv's command in clone.
func unflipBare(ctx context.Context, clone string) error {
	c, err := path(clone)
	if err != nil {
		return err
	}
	// NoAccount: the write is one key of the clone's own config
	v := gitrun.Verb{Name: "config-bare", Args: words("config", "--local", "core.bare", "false"), NoAccount: true}
	return write(ctx, "config core.bare", c.String(), v, nil)
}
