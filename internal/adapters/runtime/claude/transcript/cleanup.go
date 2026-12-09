package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// DefaultCleanupDays is how long Claude keeps a transcript where its
// settings do not say: its own default for cleanupPeriodDays.
const DefaultCleanupDays = 30

// CleanupDays is cleanupPeriodDays in the user settings of the config home
// at home, read only: how far back its transcripts reach.
// DefaultCleanupDays where the file does not read or holds no count of 1
// or more.
func CleanupDays(home string) int {
	b, err := os.ReadFile(filepath.Join(home, "settings.json")) //nolint:gosec // Claude's own settings, read
	if err != nil {
		return DefaultCleanupDays
	}
	var s struct {
		Days *int `json:"cleanupPeriodDays"`
	}
	if json.Unmarshal(b, &s) != nil || s.Days == nil || *s.Days < 1 {
		return DefaultCleanupDays
	}
	return *s.Days
}
