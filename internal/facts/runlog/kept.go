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

	"github.com/birdtable/skein/internal/kernel/folder"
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
	Why     string `json:"why,omitempty"`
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
	b, err := json.Marshal(keptLine{Repo: l.Repo, Runs: l.Runs, File: l.File, Text: l.Text, Message: l.Message, Team: l.Team, Who: l.Who, Why: l.Why})
	if err != nil {
		return err
	}
	return write.File(filepath.Join(k.Dir, l.name()), append(b, '\n'), write.Mode(0o600))
}

// errBadLines is kept files that do not read as lines.
var errBadLines = errors.New("kept lines that do not read")

// Unlisted is whether err, Waiting's, left the folder itself unread, so
// whether a line waits is not known.
func Unlisted(err error) bool { return err != nil && !errors.Is(err, errBadLines) }

// Waiting is the lines kept, oldest first; a file that does not
// read as a line is left where it is and named in the error beside the rest.
func (k Kept) Waiting() ([]Entry, error) {
	files, err := folder.Entries(k.Dir)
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
		out = append(out, held{at, Entry{Repo: v.Repo, Runs: v.Runs, File: v.File, Text: v.Text, Message: v.Message, Team: v.Team, Who: v.Who, Why: v.Why, Held: at}})
	}
	slices.SortStableFunc(out, func(a, b held) int { return a.at.Compare(b.at) })
	lines := make([]Entry, len(out))
	for i, h := range out {
		lines[i] = h.e
	}
	if len(bad) > 0 {
		return lines, fmt.Errorf("%w, left in %s: %s", errBadLines, k.Dir, strings.Join(bad, ", "))
	}
	return lines, nil
}

// Done lets go of l, written, and of the mark that its writer was told.
func (k Kept) Done(l Entry) error {
	_ = os.Remove(filepath.Join(k.Dir, l.name()+toldMark)) //nolint:errcheck // one left behind marks no line
	err := os.Remove(filepath.Join(k.Dir, l.name()))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// toldMark ends the name of the file beside a line that says its writer was
// told it waits: not a .json, so Waiting does not read it as a line.
const toldMark = ".told"

// ID names l among the lines kept.
func (e Entry) ID() string { return strings.TrimSuffix(e.name(), ".json") }

// Told marks the line id told to its writer, and does nothing where it was
// written meanwhile.
func (k Kept) Told(id string) error {
	line := filepath.Join(k.Dir, filepath.Base(id)+".json")
	if _, err := os.Stat(line); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return write.File(line+toldMark, nil, write.Mode(0o600))
}

// IsTold is whether l's writer was told it waits.
func (k Kept) IsTold(l Entry) bool {
	_, err := os.Stat(filepath.Join(k.Dir, l.name()+toldMark))
	return err == nil
}

// failingFile marks that the writes of the lines kept are failing: not a
// .json, so Waiting does not read it as a line.
const failingFile = "failing"

type failing struct {
	Since time.Time `json:"since"`
	Why   string    `json:"why"`
}

// Failed marks a write that failed at now for why, and is when the spell of
// failures began.
func (k Kept) Failed(now time.Time, why string) (time.Time, error) {
	since := now
	if was, _, ok := k.Failing(); ok {
		since = was
	}
	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return since, err
	}
	b, err := json.Marshal(failing{Since: since, Why: why})
	if err != nil {
		return since, err
	}
	return since, write.File(filepath.Join(k.Dir, failingFile), b, write.Mode(0o600))
}

// Failing is when and why the writes began to fail, false where the last
// one did not; a mark that does not read is none.
func (k Kept) Failing() (since time.Time, why string, ok bool) {
	b, err := os.ReadFile(filepath.Join(k.Dir, failingFile))
	var f failing
	if err != nil || json.Unmarshal(b, &f) != nil {
		return time.Time{}, "", false
	}
	return f.Since, f.Why, true
}

// Recovered takes the mark away.
func (k Kept) Recovered() error {
	err := os.Remove(filepath.Join(k.Dir, failingFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
