package unsent

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Agents is, for each agent of project, the time of its latest event of a
// session with no row that is not after to. An event of no session is skein's
// own record of the agent, which puts none of its rows behind. A file that is
// not an event names no agent.
func Agents(state, project string, to time.Time) (map[string]time.Time, error) {
	dir := filepath.Join(state, project, folder)
	names, err := held(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n)) //nolint:gosec // a name read from skein's own folder
		if errors.Is(err, fs.ErrNotExist) {
			continue // its row was written meanwhile
		}
		if err != nil {
			return nil, err
		}
		var e spec.SpoolEvent
		if json.Unmarshal(b, &e) != nil || e.Agent == "" || e.Session == "" || e.TS.After(to) {
			continue
		}
		if e.TS.After(out[e.Agent]) {
			out[e.Agent] = e.TS
		}
	}
	return out, nil
}
