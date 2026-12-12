package runlog

// The lines that wait for the forge: a NOW line a worker's writer holds
// for its next write, and one whose write met failures that pass past its
// tries, each kept on the machine, a file to a line, until a write takes it.
// A line kept is a hand-over not lost; R9: keeping fails open, so a folder
// that can't be written says the line is lost, never that it is kept.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"
)

// Kept is the folder where a project's kept lines wait.
type Kept struct{ Dir string }

// keptLine is a file of the folder: one line and where it goes.
type keptLine struct {
	Repo    string `json:"repo"`
	Runs    string `json:"runs"`
	File    string `json:"file"`
	Text    string `json:"text"`
	Message string `json:"message"`
	Team    string `json:"team,omitempty"`
	Who     string `json:"who,omitempty"`
}

// name is the file a line is kept in: the same line is kept once.
func (e Entry) name() string {
	h := sha256.Sum256([]byte(e.Repo + "\x00" + e.File + "\x00" + e.Text))
	return hex.EncodeToString(h[:10]) + ".json"
}

// Keep holds l until Take gives it back.
func (k Kept) Keep(l Entry) error {
	if k.Dir == "" {
		return errors.New("no folder to keep the line in")
	}
	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(keptLine{Repo: l.Repo, Runs: l.Runs, File: l.File, Text: l.Text, Message: l.Message, Team: l.Team, Who: l.Who})
	if err != nil {
		return err
	}
	return write.File(filepath.Join(k.Dir, l.name()), append(b, '\n'), write.Mode(0o600))
}

// Waiting is the lines kept, oldest first; a file that does not
// read as a line is left where it is and named in the error beside the rest.
func (k Kept) Waiting() ([]Entry, error) {
	files, err := os.ReadDir(k.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type held struct {
		at time.Time
		e  Entry
	}
	var out []held
	var bad []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(k.Dir, f.Name()))
		var v keptLine
		if err != nil || json.Unmarshal(b, &v) != nil || v.Repo == "" || v.File == "" || v.Text == "" {
			bad = append(bad, f.Name())
			continue
		}
		var at time.Time
		if fi, err := f.Info(); err == nil {
			at = fi.ModTime()
		}
		out = append(out, held{at, Entry{Repo: v.Repo, Runs: v.Runs, File: v.File, Text: v.Text, Message: v.Message, Team: v.Team, Who: v.Who}})
	}
	slices.SortStableFunc(out, func(a, b held) int { return a.at.Compare(b.at) })
	lines := make([]Entry, len(out))
	for i, h := range out {
		lines[i] = h.e
	}
	if len(bad) > 0 {
		return lines, fmt.Errorf("kept lines that do not read, left in %s: %s", k.Dir, strings.Join(bad, ", "))
	}
	return lines, nil
}

// Done lets go of l, written.
func (k Kept) Done(l Entry) error {
	err := os.Remove(filepath.Join(k.Dir, l.name()))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
