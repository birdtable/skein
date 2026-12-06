package claude

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Conversation is whether claude --resume can find session, a session run
// in cwd: Yes when its transcript is in one of homes or at one of also (the
// binding's own path), No only when every place answered that no such file
// is there, and Unread when a place could not be looked in, never No.
// A session whose claude exited before its first turn has no transcript.
func Conversation(homes []Home, cwd, session string, also ...string) spec.Tri {
	if session == "" {
		return spec.No
	}
	var paths []string
	for _, p := range also {
		if p != "" {
			paths = append(paths, p)
		}
	}
	unread := cwd == "" || len(homes) == 0
	cwds := []string{}
	if cwd != "" {
		cwds = append(cwds, cwd)
		// Claude names the folder from the cwd it was given, links followed.
		if r, err := filepath.EvalSymlinks(cwd); err == nil && r != cwd {
			cwds = append(cwds, r)
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			unread = true
		}
	}
	for _, h := range homes {
		for _, c := range cwds {
			paths = append(paths, transcript.Path(h.Dir, c, session))
		}
	}
	for _, p := range paths {
		_, err := os.Stat(p)
		switch {
		case err == nil:
			return spec.Yes
		case !errors.Is(err, fs.ErrNotExist):
			unread = true
		}
	}
	if unread {
		return spec.Unread
	}
	return spec.No
}

// ConversationIn is Conversation in the home of label only, "" for every
// home. A label no home has holds nothing skein can look in: Unread.
func ConversationIn(homes []Home, label, cwd, session string, also ...string) spec.Tri {
	if label == "" {
		return Conversation(homes, cwd, session, also...)
	}
	var in []Home
	for _, h := range homes {
		if h.Label == label {
			in = append(in, h)
		}
	}
	if len(in) == 0 {
		return spec.Unread
	}
	return Conversation(in, cwd, session, also...)
}

// Found is one transcript of a session: the home it is in, its path and
// its size in bytes.
type Found = spec.FoundTranscript

// Find is every transcript of session in homes, projects/*/<session>.jsonl,
// and what could not be looked in. session must be a UUID, so it
// cannot carry a path.
func Find(homes []Home, session string) (found []Found, unread []string) {
	if !uuid.MatchString(session) {
		return nil, []string{session + " is not a session id"}
	}
	for _, h := range homes {
		hits, err := filepath.Glob(filepath.Join(h.Dir, "projects", "*", session+".jsonl"))
		if err != nil {
			unread = append(unread, h.Label+": "+err.Error())
			continue
		}
		for _, p := range hits {
			fi, err := os.Stat(p)
			if err != nil {
				unread = append(unread, h.Label+": "+err.Error())
				continue
			}
			found = append(found, Found{Home: h, Path: p, Size: fi.Size()})
		}
	}
	return found, unread
}
