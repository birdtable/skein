package inbox

// The stop's wait is read and written here, the store of the
// agent's notes: the files it compares, and the one file that says which
// wait is the agent's now. So is the file that says a session's start has
// its answer, which the bind's wake waits for. The hook decides; this only
// reads and writes.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Stamp is each path's size and time, one string to compare: a file that
// changed reads differently, whether or not the OS told anyone.
func Stamp(paths ...string) string {
	var s strings.Builder
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(&s, "%s %d %d;", p, fi.Size(), fi.ModTime().UnixNano())
		} else {
			s.WriteString(p + " none;")
		}
	}
	return s.String()
}

// The agent's files that say one thing each, in its folder.
const (
	waitFile     = "wait"     // whose wait is the agent's now
	answeredFile = "answered" // which session's start has its answer
)

// says writes who as all the agent's file name holds.
func says(d paths.Dirs, project, agent, name, who string) error {
	dir, err := folder(d, project, agent)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return fwrite.File(filepath.Join(dir, name), []byte(who), fwrite.Mode(0o600))
}

// said is whether the agent's file name holds who, written since from.
func said(d paths.Dirs, project, agent, name, who string, from time.Time) bool {
	dir, err := folder(d, project, agent)
	if err != nil {
		return false
	}
	p := filepath.Join(dir, name)
	fi, err := os.Stat(p)
	if err != nil || fi.ModTime().Before(from) {
		return false
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state folder
	return err == nil && string(b) == who
}

// ClaimWait names who the agent's one wait is now.
func ClaimWait(d paths.Dirs, project, agent, who string) error {
	return says(d, project, agent, waitFile, who)
}

// WaitHeld is whether the agent's wait file still names who.
func WaitHeld(d paths.Dirs, project, agent, who string) bool {
	return said(d, project, agent, waitFile, who, time.Time{})
}

// SaysAnswered says the start of session has its answer, which names the
// files the runtime then watches.
func SaysAnswered(d paths.Dirs, project, agent, session string) error {
	return says(d, project, agent, answeredFile, session)
}

// Answered is whether a start of session has had its answer since from: an
// older one is that of a start before, since a session starts again under
// its own id at a resume and a compaction.
func Answered(d paths.Dirs, project, agent, session string, from time.Time) bool {
	return said(d, project, agent, answeredFile, session, from)
}
