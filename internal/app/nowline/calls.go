package nowline

// The run log's share of the forge's calls: a fleet's writer asks at most
// CallsMost an hour. Each call is counted as it starts, and one past the
// hour's last is refused before it leaves the machine; a write that would
// not fit is not begun, and its lines stay held.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// CallsMost is how many calls an hour a fleet's run log may ask of the
// forge, of the 5,000 every agent of the login shares.
const CallsMost = 100

const (
	// writeCalls is what one write asks at most: the head, the folder, the
	// file's text, the head's tree, the write's four steps and the read back.
	writeCalls = 9
	// headCalls is what a Flush asks of a repo before its first write: the
	// branch's name, the head, the folder and the day's text.
	headCalls = 4
	// lookCalls is what a look for a team's log asks: its folder and the text.
	lookCalls = 2
)

// turn is one write's or one Flush's calls, each counted as it starts. Its
// calls are made one after another.
type turn struct {
	kept runlog.Kept
	// uncounted is this turn's calls that could not be kept, and err why the
	// first could not: they count for this turn alone (R9).
	uncounted int
	err       error
}

// turn is a turn of r's, and ctx for its calls.
func (r Runs) turn(ctx context.Context) (context.Context, *turn) {
	t := &turn{kept: r.Kept}
	return forgelimit.Asking(ctx, t.ask), t
}

// ask counts one call, or refuses it where the hour has had its last: a
// failure that passes, so the lines it was for are kept.
func (t *turn) ask(ctx context.Context) error {
	ok, err := t.kept.Spend(ctx, time.Now(), CallsMost-t.uncounted)
	if err != nil {
		if t.err == nil && t.kept.Dir != "" {
			t.err = fmt.Errorf("the run log's calls of GitHub are not counted past this write: %w", err)
		}
		if ok = t.left() > 0; ok {
			t.uncounted++
		}
	}
	if !ok {
		return fmt.Errorf("%w: %w", spec.ErrRunLogTransient, t.full(1))
	}
	return nil
}

// left is how many calls more the hour has.
func (t *turn) left() int {
	n := CallsMost - t.uncounted
	for _, c := range t.kept.Spent(time.Now()) {
		n -= c.N
	}
	return n
}

// room is nil where need calls more fit the hour, and else says when they do.
func (t *turn) room(need int) error {
	if t.left() >= need {
		return nil
	}
	return t.full(need)
}

// full says that the hour has no room for need calls more, and when it has.
func (t *turn) full(need int) error {
	now := time.Now()
	left, at := CallsMost-t.uncounted, now.Add(runlog.SpentOver) // the uncounted calls are the last to go
	spent := t.kept.Spent(now)
	for _, c := range spent {
		left -= c.N
	}
	for _, c := range spent {
		if left += c.N; left >= need {
			at = c.At.Add(runlog.SpentOver)
			break
		}
	}
	return fmt.Errorf("the run log's %d calls of GitHub an hour are used, so it is written again after %s", CallsMost, at.UTC().Format("15:04Z"))
}

// retries is how many of most more tries the hour has room for beside the
// write itself.
func (t *turn) retries(most int) int {
	return max(0, min(most, t.left()/writeCalls-1))
}

// lineCalls is what the write of one line of team's asks at most.
func lineCalls(team string) int {
	if team == "" {
		return writeCalls
	}
	return lookCalls + writeCalls
}

// flushCalls is what a Flush of held asks before its first write, and that
// write: each repo's head where a team's line goes to it, and a look for each
// team's log. Past CallsMost it is that, an hour with no call in it.
func flushCalls(held []runlog.Entry) int {
	n, met := writeCalls, map[string]bool{}
	first := func(k string) bool {
		was := met[k]
		met[k] = true
		return !was
	}
	for _, h := range held {
		if h.Team == "" {
			continue
		}
		if first(h.Repo) {
			n += headCalls
		}
		if first(h.Repo + "\x00" + h.File + "\x00" + h.Team) {
			n += lookCalls
		}
	}
	return min(n, CallsMost)
}
