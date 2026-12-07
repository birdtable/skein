package prune

// The files an older skein kept a project's notices in, beside its agents
// folder in skein's state: which episode was told and when a failed send
// was tried again. Notices are rows in the fleet's database now, and
// nothing reads these files, so a prune of the whole roster removes them.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// leftovers are the names of those files in the project's state folder.
func leftovers() []string { return []string{"notified.json", "notify-retry.json"} }

// oldNotices is an item for each leftover beside agents that is there:
// one that goes, or one that could not be read, which stays.
func oldNotices(agents string) []Item {
	if agents == "" {
		return nil
	}
	var out []Item
	for _, name := range leftovers() {
		path := filepath.Join(filepath.Dir(agents), name)
		_, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		it := Item{Path: path, Why: "could not be read, so it stays"}
		if err == nil {
			it = weigh(Item{Path: path})
		}
		if it.Why == "" {
			it.Delete, it.Why = true, "an older skein kept notices in it; they are rows in the fleet's database now, and nothing reads it"
		}
		out = append(out, it)
	}
	return out
}
