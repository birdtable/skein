package nowline

// The run log's share of the forge's calls: a fleet's writer asks at most
// CallsMost an hour, and a write that would pass that waits, its lines held.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/runcost"
)

// CallsMost is how many calls an hour a fleet's run log may ask of the
// forge, of the 5,000 every agent of the login shares.
const CallsMost = 100

// writeCalls is what one write asks at most: the head, the folder, the
// file's text, the head's tree, the write's four steps and the read back.
const writeCalls = 9

// asked is how many of the forge's plain calls this process has started:
// nothing but the run log's writes asks one in a fleet's worker.
func asked() int { return int(runcost.Read(nil).Starts["gh api"]) }

// turn is one write's or one Flush's calls, counted from its start.
type turn struct {
	kept  runlog.Kept
	spent []runlog.Calls
	from  int
}

func (r Runs) turn() turn {
	return turn{kept: r.Kept, spent: r.Kept.Spent(time.Now()), from: asked()}
}

// left is how many calls more the hour has.
func (t turn) left() int {
	n := CallsMost - (asked() - t.from)
	for _, c := range t.spent {
		n -= c.N
	}
	return n
}

// room is nil where one more write fits the hour, and else says when it does.
func (t turn) room() error {
	left := t.left()
	if left >= writeCalls {
		return nil
	}
	at := time.Now().Add(runlog.SpentOver) // this turn's own calls, the last to go
	for _, c := range t.spent {
		if left += c.N; left >= writeCalls {
			at = c.At.Add(runlog.SpentOver)
			break
		}
	}
	return fmt.Errorf("the run log's %d calls of GitHub an hour are used, so it is written again after %s", CallsMost, at.UTC().Format("15:04Z"))
}

// retries is how many of most more tries the hour has room for beside the
// write itself.
func (t turn) retries(most int) int {
	return max(0, min(most, t.left()/writeCalls-1))
}

// end keeps what the turn asked.
func (t turn) end() error { return t.kept.Spend(time.Now(), asked()-t.from) }
