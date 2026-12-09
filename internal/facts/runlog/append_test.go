package runlog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// remote is a run repo's main that other seats push to: each Push lands
// only on the commit's own base, and every commit made before the next
// lines lands is stale.
type remote struct {
	main    int // how many commits main holds
	busy    int // pushes by others that land before each of ours
	commits int
	pushes  int
	bases   map[string]int
	refuse  error
}

func (r *remote) CommitLine(_ context.Context, _ spec.RunLogLine) (string, string, error) {
	r.commits++
	c := fmt.Sprintf("c%d", r.commits)
	r.bases[c] = r.main
	return c, fmt.Sprint(r.main), nil
}

func (r *remote) Push(_ context.Context, _, commit, _ string) error {
	r.pushes++
	if r.refuse != nil {
		return r.refuse
	}
	if r.busy > 0 {
		r.busy--
		r.main++
	}
	if r.bases[commit] != r.main {
		return fmt.Errorf("main is at %d: %w", r.main, ErrNotFastForward)
	}
	r.main++
	return nil
}

// A line whose push meets a main another seat moved is fetched and
// committed again and lands, within the retries; past them it is refused,
// naming the tries; a push refused for another reason is never retried.
//
// What it costs when this fails: a seat's NOW line is lost on a busy run
// log, or is pushed again on the stale base forever, or a refusal that is
// not a race (no login, no such branch) is hammered.
func TestALineRefusedAsStaleIsCommittedAgainWithinItsRetries(t *testing.T) {
	t.Parallel()
	l := Entry{Clone: "fleet", Branch: "main", Runs: "docs/runs", File: "docs/runs/today.md", Text: "NOW (hub): x", Message: "runs: hub"}

	r := &remote{busy: 2, bases: map[string]int{}}
	commit, err := Append(t.Context(), r, r, l, 3)
	if err != nil || commit != "c3" || r.pushes != 3 {
		t.Errorf("two lines landing first: %q, %v after %d pushes, want c3 on the third", commit, err, r.pushes)
	}

	r = &remote{busy: 5, bases: map[string]int{}}
	if _, err := Append(t.Context(), r, r, l, 2); !errors.Is(err, ErrNotFastForward) || !strings.Contains(err.Error(), "3 tries") || r.pushes != 3 {
		t.Errorf("past the retries: %v after %d pushes, want refused after 3", err, r.pushes)
	}

	r = &remote{bases: map[string]int{}, refuse: errors.New("no login")}
	if _, err := Append(t.Context(), r, r, l, 3); err == nil || r.pushes != 1 {
		t.Errorf("a refusal that is not a race: %v after %d pushes, want it once", err, r.pushes)
	}
}
