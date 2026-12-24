package account

// What a person keeps in a config home that another home may lack: the
// subagents in agents/, the hooks in settings.json, and an organisation's
// policy file. A licence's home is its own, so a start there does not have
// what the default home has. Names and counts only, and
// never a value or a credential; nothing is written to any home.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/folder"
)

// PolicyFile is the file an organisation's policy is delivered in.
const PolicyFile = "policy-limits.json"

// Features is what one home holds of the two things a start would miss.
// An Unread string is why that count could not be taken: a count is never 0
// for a folder that was not read.
type Features struct {
	// Agents is the number of files in agents/.
	Agents       int
	AgentsUnread string
	// Hooks is the number of events settings.json's hooks key names.
	Hooks       int
	HooksUnread string
}

// ReadFeatures is what the home at dir holds. A folder or a file that is
// not there counts 0; one that cannot be read says so.
func ReadFeatures(dir string) Features {
	var f Features
	es, err := folder.Entries(filepath.Join(dir, "agents"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		f.AgentsUnread = reason(err)
	default:
		for _, e := range es {
			if !e.IsDir() {
				f.Agents++
			}
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "settings.json")) //nolint:gosec // Claude's own settings, read
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		f.HooksUnread = reason(err)
	default:
		var s struct {
			Hooks map[string]json.RawMessage `json:"hooks"`
		}
		if json.Unmarshal(b, &s) != nil {
			f.HooksUnread = "settings.json is not JSON"
			break
		}
		f.Hooks = len(s.Hooks)
	}
	return f
}

// reason is why a read failed, without the path an error carries.
func reason(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "permission denied"
	}
	return "could not be read"
}

// Differs is a warning for each thing the default home holds that the home
// labelled label does not, and for each it could not be read for. A default
// that could not be read is compared with nothing.
func Differs(label string, def, h Features) []string {
	var out []string
	switch {
	case h.AgentsUnread != "":
		out = append(out, fmt.Sprintf("the %s home's agents/ was not read: %s", label, h.AgentsUnread))
	case def.AgentsUnread == "" && def.Agents > 0 && h.Agents == 0:
		out = append(out, fmt.Sprintf("the %s home has no agents/ (the default has %d)", label, def.Agents))
	}
	switch {
	case h.HooksUnread != "":
		out = append(out, fmt.Sprintf("the %s home's settings.json hooks were not read: %s", label, h.HooksUnread))
	case def.HooksUnread == "" && def.Hooks > 0 && h.Hooks == 0:
		out = append(out, fmt.Sprintf("the %s home has no hooks in settings.json (the default has %d)", label, def.Hooks))
	}
	return out
}

// HasPolicy is whether the home at dir holds an organisation's policy file.
// It is looked for and never opened, so no value of it is read. unread
// is why it could not be told.
func HasPolicy(dir string) (has bool, unread string) {
	_, err := os.Stat(filepath.Join(dir, PolicyFile))
	switch {
	case err == nil:
		return true, ""
	case errors.Is(err, fs.ErrNotExist):
		return false, ""
	}
	return false, reason(err)
}
