package claude

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// LockStale is how old Claude's lock on its .claude.json is before it is
// taken to be left by a process that died: proper-lockfile's default, which
// Claude 2.1.335 keeps for that lock.
const LockStale = 10 * time.Second

// lockWait is how long lockGlobal waits for a live holder before it refuses,
// and lockPoll how often it looks again. A test shortens them.
var (
	lockWait = 5 * time.Second
	lockPoll = 20 * time.Millisecond
)

// lockGlobal takes Claude's own lock on its .claude.json at path, the folder
// <path>.lock, as Claude 2.1.335 does for every save of it: it reads the file
// under the lock, changes it and writes it back, so a write made outside the
// lock while it holds it is lost under its save. A lock older than LockStale
// is a dead holder's and is taken over,
// as Claude takes it over. A live holder is waited for up to lockWait, then
// refused by name, saying what skein was doing. unlock gives it back.
func lockGlobal(path, what string) (unlock func(), err error) {
	lock := path + ".lock"
	deadline := time.Now().Add(lockWait)
	for {
		err := os.Mkdir(lock, 0o700)
		if err == nil {
			return func() { _ = os.Remove(lock) }, nil // a lock taken over from us is not ours to report
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("taking Claude's lock %s while it %s: %w", lock, what, err)
		}
		if fi, serr := os.Stat(lock); serr == nil && time.Since(fi.ModTime()) > LockStale {
			_ = os.Remove(lock) // a dead holder's: whoever makes it next holds it
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s is held by a live session for %s while skein %s: nothing was changed, try again", lock, lockWait, what)
		}
		time.Sleep(lockPoll)
	}
}
