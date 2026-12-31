package words

import (
	"fmt"

	"github.com/dustin/go-humanize/english"
)

// RecordsUnread is why an agent no record speaks for is unknown where n
// session records of its fleet could not be read: one of them may be its.
func RecordsUnread(n int) string {
	return fmt.Sprintf("%s here could not be read, and may be this agent's", english.Plural(n, "session record", "session records"))
}

// EndUnread is why how an agent's last session ended is not known, where its
// fleet's history was read and holds no start of it, or was not read: err
// is why, nil for one that does not say.
func EndUnread(read bool, err error) string {
	switch {
	case read:
		return "the fleet's history holds no start of it, so whether it stood down cleanly is not known"
	case err != nil:
		return "the fleet's history, which says whether it stood down cleanly, could not be read: " + err.Error()
	}
	return "the fleet's history, which says whether it stood down cleanly, could not be read"
}
