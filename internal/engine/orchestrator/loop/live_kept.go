package loop

// What was read of a down agent's folder, kept across a fleet's rounds and
// the Commands served beside them. While no session runs in it, such a folder
// changes only by hand, and a reading of it is about seven git programs. A
// read of the fleet reads at most liveAnew folders anew, the longest unread
// first, so no state of a fleet, or of its git, has one read them all.

import (
	"context"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// liveKeptFor is how long any reading of a down agent's folder is kept,
	// one that could not read it too.
	liveKeptFor = 5 * time.Minute
	// cleanKeptFor is how long a clean one is, while the folder's git files
	// stand (Closing.Stamp): they don't show an edit nobody staged.
	cleanKeptFor = 30 * time.Minute
	// liveAnew is how many folders one read of the fleet reads anew.
	liveAnew = 8
)

// LiveKept is what was read of each folder of one fleet, by folder. It is
// safe for a round and a Command at once; no lock is held while git runs.
type LiveKept struct {
	mu sync.Mutex
	by map[string]liveSeen
}

type liveSeen struct {
	ran, at time.Time // the agent's last run then, and when it was read
	why     string    // its live work, "" for none or for unread
	clean   bool      // read, with nothing changed and nothing unpushed
	stamp   fingerprint.Print
	reading bool // someone reads it now
}

type fleetKey struct{ state, project string }

// lived is each fleet's record: the process's, as its rounds and its
// Commands have crews of their own.
var lived = struct { //nolint:gochecknoglobals // the process's, as its turns are
	sync.Mutex
	by map[fleetKey]*LiveKept
}{by: map[fleetKey]*LiveKept{}}

// LiveOf is this process's record of project's folders, state being skein's
// state folder.
func LiveOf(state, project string) *LiveKept {
	lived.Lock()
	defer lived.Unlock()
	k := fleetKey{state, project}
	if lived.by[k] == nil {
		lived.by[k] = &LiveKept{}
	}
	return lived.by[k]
}

// readAt is when each of dirs was last read, the zero time for never.
func (k *LiveKept) readAt(dirs []string) map[string]time.Time {
	out := make(map[string]time.Time, len(dirs))
	if k == nil {
		return out
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, d := range dirs {
		out[d] = k.by[d].at
	}
	return out
}

// take is what is kept of dir for the run that began at ran, and whether the
// caller is to read it anew and put it: only where it is due, nobody reads it
// already and left, the reads the caller may still make, is above 0.
func (k *LiveKept) take(dir string, ran, now time.Time, left *int) (why string, anew bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.by[dir]
	same := s.ran.Equal(ran)
	if same {
		why = s.why
	}
	if same && s.stands(now) || s.reading || *left == 0 {
		return why, false
	}
	*left--
	if k.by == nil {
		k.by = map[string]liveSeen{}
	}
	s.reading = true
	k.by[dir] = s
	return why, true
}

// put keeps s as dir's reading, and ends the caller's turn at it.
func (k *LiveKept) put(dir string, s liveSeen) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.by[dir] = s
}

// stands is whether s still answers for its folder at now.
func (s liveSeen) stands(now time.Time) bool {
	switch age := now.Sub(s.at); {
	case s.at.IsZero():
		return false
	case age < liveKeptFor:
		return true
	case !s.clean || age >= cleanKeptFor:
		return false
	}
	_, moved := s.stamp.Moved()
	return !moved
}

// liveIn is the live work in dir, an agent's folder whose last run began at
// ran: as c keeps it, or read, while left is above 0. A folder whose turn has
// not come has what was last read of that run, else none. Only work read as
// there counts: an unread folder is no live work, though it holds a stop
// (R3, R5). A crew that keeps nothing reads every folder: with no record of
// what it read, a limit would leave the same ones unread each time.
func (c *Crew) liveIn(ctx context.Context, dir string, ran time.Time, left *int) string {
	if c.Lived == nil {
		why, _ := c.liveNow(ctx, dir)
		return why
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	why, anew := c.Lived.take(dir, ran, now(), left)
	if !anew {
		return why
	}
	s := liveSeen{ran: ran}
	defer func() { s.at = now(); c.Lived.put(dir, s) }()
	// before git reads, so what changes under the reading moves it
	s.stamp = c.Stand.Stamp(dir)
	var st spec.Settled
	s.why, st = c.liveNow(ctx, dir)
	s.clean = st.Dirty != nil && *st.Dirty == 0 && st.Unpushed != nil && *st.Unpushed == 0
	return s.why
}

// liveNow is the live work git reads in dir now, "" for none or for unread,
// with what was counted.
func (c *Crew) liveNow(ctx context.Context, dir string) (string, spec.Settled) {
	why, st := c.Stand.Unsaved(ctx, dir, false)
	if !counted(st.Dirty) && !counted(st.Unpushed) {
		why = ""
	}
	return why, st
}
