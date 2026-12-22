package gitread

// What a clone's last fetch said, kept beside FETCH_HEAD so a fetch that
// fails where nobody watches is still seen by status, doctor and the brief
// (#334). Fetch writes it; reading it is read-only. A lock a fetch stopped
// on is named and never removed: moving it aside is a person's (R1).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	filewrite "github.com/birdtable/go-files/write"
)

// FetchFailure is a clone's fetch that failed and has not succeeded since.
type FetchFailure struct {
	// At is when the fetch failed first, so a failure repeated every minute
	// still says how long the clone has not synced.
	At  time.Time `json:"at"`
	Err string    `json:"err"`
	// Lock is the lock file the fetch stopped on, "" for any other failure.
	Lock string `json:"lock,omitempty"`
}

func failurePath(clone string) string {
	return filepath.Join(clone, ".git", "skein-fetch-failed.json")
}

// lockedAt picks the lock file out of git's "Unable to create '<path>.lock'".
var lockedAt = regexp.MustCompile(`Unable to create '([^']+\.lock)'`)

// RecordFetch keeps err as clone's fetch failure, or forgets the failure when
// err is nil. It fails open (R9): a record that can't be written is a fetch
// error the caller still has.
func RecordFetch(clone string, err error, now time.Time) {
	p := failurePath(clone)
	if err == nil {
		_ = os.Remove(p) //nolint:errcheck // nothing to forget is fine
		return
	}
	f := FetchFailure{At: now, Err: err.Error()}
	if prev, ok := ReadFetchFailure(clone); ok {
		f.At = prev.At
	}
	if m := lockedAt.FindStringSubmatch(f.Err); m != nil {
		f.Lock = gitPath([]byte(m[1]))
	}
	b, merr := json.Marshal(f)
	if merr != nil {
		return
	}
	_ = filewrite.File(p, append(b, '\n'), filewrite.Mode(0o600)) //nolint:errcheck // fails open
}

// ReadFetchFailure is clone's recorded fetch failure, if its last fetch
// failed. A record that can't be read is none.
func ReadFetchFailure(clone string) (FetchFailure, bool) {
	b, err := os.ReadFile(failurePath(clone)) //nolint:gosec // skein's own file in the clone
	if err != nil {
		return FetchFailure{}, false
	}
	var f FetchFailure
	if json.Unmarshal(b, &f) != nil || f.Err == "" {
		return FetchFailure{}, false
	}
	return f, true
}

// Line is the failure as status, doctor and the brief say it. A lock is
// named with where it is, and left to a person.
func (f FetchFailure) Line(clone string) string {
	why, _, _ := strings.Cut(f.Err, "\n") // git adds a paragraph of advice
	s := fmt.Sprintf("%s has not fetched since %s: %s", clone, f.At.Local().Format("2006-01-02 15:04"), why)
	if f.Lock != "" {
		s += fmt.Sprintf(" (%s is a lock skein did not take, and skein leaves it: a person removes it once no git runs there)", f.Lock)
	}
	return s
}
