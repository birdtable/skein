package lifecycle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// settingsWriter hands back its bytes and its error.
type settingsWriter struct {
	b   []byte
	err error
}

func (w settingsWriter) SettingsFile(spec.SettingsSpec) ([]byte, error) { return w.b, w.err }

// A settings file the runtime wrote without what it could not read is
// written, and what it left out is told apart from a failure; a failure
// writes nothing (R5, G-528).
//
// What it costs when this fails: a start stops over an unreadable plugin
// list, or starts on no settings file, or nobody is told the list was
// left out.
func TestWriteSettingsKeepsAReadPastApart(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "settings.json")
	readPast := fmt.Errorf("left out: %w", spec.ErrUnread)
	unread, err := WriteSettings(settingsWriter{b: []byte("{}\n"), err: readPast}, spec.SettingsSpec{}, p)
	if b, _ := os.ReadFile(p); err != nil || !errors.Is(unread, spec.ErrUnread) || string(b) != "{}\n" {
		t.Errorf("a read past: unread %v, err %v, file %q", unread, err, b)
	}
	q := filepath.Join(t.TempDir(), "settings.json")
	if unread, err := WriteSettings(settingsWriter{err: errors.New("boom")}, spec.SettingsSpec{}, q); err == nil || unread != nil {
		t.Errorf("a failure: unread %v, err %v", unread, err)
	}
	if _, err := os.Stat(q); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a failure wrote the file: %v", err)
	}
}
