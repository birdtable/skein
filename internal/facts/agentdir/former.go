package agentdir

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/write"
)

// former is the file in an agent's folder that holds the names it had. It moves
// with the folder, so it is read under the agent's name of today.
const former = "former-names.json"

// A Former is a name an agent had, and when it was renamed from it: from then on
// the name may be another agent's.
type Former struct {
	Name  string    `json:"name"`
	Until time.Time `json:"until"`
}

// FormerNames are the names the agent whose folder is dir had, the last first, none
// where it was never renamed.
func FormerNames(dir string) ([]Former, error) {
	p := filepath.Join(dir, former)
	b, err := os.ReadFile(p) //nolint:gosec // skein's own file in its state folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []Former
	if err := json.Unmarshal(b, &names); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return names, nil
}

// KeepFormer adds name, which the agent whose folder is dir is renamed from at at, to
// its former names; a rename made again after it failed adds it once. A folder that is
// not there keeps nothing.
func KeepFormer(dir, name string, at time.Time) error {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	names, err := FormerNames(dir)
	if err != nil {
		return err
	}
	if len(names) > 0 && names[0].Name == name {
		names = names[1:]
	}
	b, err := json.Marshal(append([]Former{{Name: name, Until: at.UTC()}}, names...))
	if err != nil {
		return err
	}
	return write.File(filepath.Join(dir, former), append(b, '\n'), write.Mode(0o600))
}
