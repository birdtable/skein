package runlog

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNotFastForward is a push the remote refused because its branch moved
// past the commit's parent: another line landed first.
var ErrNotFastForward = errors.New("the remote's branch moved on: not a fast-forward")

// A Committer commits line, appended to file, onto origin's branch as just
// fetched into clone, file a run log in the runs folder runs, and answers the commit and the one it sits on. It is
// internal/adapters/git's Writer.CommitLine.
type Committer interface {
	CommitLine(ctx context.Context, l spec.RunLogLine) (commit, base string, err error)
}

// A Pusher pushes commit, by its name, to origin's branch, and answers
// ErrNotFastForward, wrapped, when origin's branch moved past its parent.
type Pusher interface {
	Push(ctx context.Context, clone, commit, branch string) error
}

// An Entry is one line for a run log: where it goes and what it says.
type Entry = spec.RunLogLine

// Append commits l onto origin's branch as just fetched and pushes it by
// name. A push refused as not a fast-forward fetches and commits again,
// at most retries times more, so a busy run log takes the line on a later
// try and never on a stale base. It answers the commit that landed. Any
// other failure, and the last refusal past retries, ends it, the line
// unwritten and saying how many tries were made.
func Append(ctx context.Context, c Committer, p Pusher, l Entry, retries int) (string, error) {
	for try := 0; ; try++ {
		commit, _, err := c.CommitLine(ctx, l)
		if err != nil {
			return "", err
		}
		err = p.Push(ctx, l.Clone, commit, l.Branch)
		switch {
		case err == nil:
			return commit, nil
		case !errors.Is(err, ErrNotFastForward):
			return "", err
		case try >= retries:
			return "", fmt.Errorf("%s: %d tries, each refused as another line landed first: %w", l.File, try+1, err)
		case ctx.Err() != nil:
			return "", ctx.Err()
		}
	}
}
