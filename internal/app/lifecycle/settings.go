package lifecycle

import (
	"errors"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WriteSettings writes the launch's settings file at path, as w makes it
// from s. unread is what the file was written without, because the runtime
// could not read it (plugins_enabled's known plugins, G-528): the start goes
// on, and says so (R5). err is a file that was not written.
func WriteSettings(w spec.SettingsWriter, s spec.SettingsSpec, path string) (unread, err error) {
	b, err := w.SettingsFile(s)
	if errors.Is(err, spec.ErrUnread) {
		unread, err = err, nil
	}
	if err != nil {
		return nil, err
	}
	return unread, write.File(path, b, write.Mode(0o600))
}
