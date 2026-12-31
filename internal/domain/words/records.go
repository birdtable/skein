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
