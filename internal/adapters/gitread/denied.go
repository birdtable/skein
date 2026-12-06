package gitread

// A fetch that git refused for want of a login is the A-1 access finding of
// a repo already cloned (G-614, #593). It is read from the fetch the plan
// already makes: git's words are classified, and nothing more is asked of
// the network. A failure that is not the login's (a lock, a timeout, an
// unreachable host) stays the error it was.

import (
	"context"
	"errors"
	"strings"

	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// deniedWords are git's words for a login the remote refused. A word of
// the network or the clone's own state (a lock, "could not read from remote
// repository" alone) is not among them.
var deniedWords = []string{
	"authentication failed", "could not read username", "could not read password",
	"permission denied", "terminal prompts disabled", "invalid username or password",
	"returned error: 401", "returned error: 403", "requested url returned error: 401",
	"requested url returned error: 403", "repository not found", "access denied",
}

// denied is an error that is access.ErrDenied and keeps its words.
type denied struct {
	error
	// where is where the login is set, read from the clone's remote.
	where string
}

// Is makes a denied error access.ErrDenied.
func (d denied) Is(target error) bool { return target == access.ErrDenied }

// Unwrap is the fetch error with its words.
func (d denied) Unwrap() error { return d.error }

// markDenied is err, an error that is access.ErrDenied when git refused the
// login, with the same text.
func markDenied(err error) error {
	if err == nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}
	said := strings.ToLower(err.Error())
	for _, w := range unreachable {
		if strings.Contains(said, w) {
			return err
		}
	}
	for _, w := range deniedWords {
		if strings.Contains(said, w) {
			return denied{error: err}
		}
	}
	return err
}

// Reading is the A-1 reading for repo from this fetch, which git refused for
// want of a login: No, in git's words.
func (d denied) Reading(repo string) access.Access {
	said := strings.TrimPrefix(d.Error(), "git fetch: ")
	return access.Access{Check: access.Git, Of: repo, Got: spec.No, Detail: "fetch: " + gitSaid(said), Where: d.where}
}

// withWhere is err with where the login is set, read from clone's origin,
// when err is a refused login; any other error is as it was.
func withWhere(ctx context.Context, clone string, err error) error {
	d, ok := err.(denied) //nolint:errorlint // markDenied's own value, not a wrapped one
	if !ok {
		return err
	}
	u, _ := originURL(ctx, clone) //nolint:errcheck // no origin names no helper
	d.where = credentialWhere(ctx, u)
	return d
}
