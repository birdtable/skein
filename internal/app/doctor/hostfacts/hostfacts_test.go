package hostfacts

import (
	"errors"
	"io/fs"
	"testing"
)

// What it costs when this fails: a machine with no wsl.conf is told its
// systemd is unread, or one it could not read is told it is off.
func TestConfTellsAMissingConfFromAnUnreadOne(t *testing.T) {
	t.Parallel()
	missing := func(string) ([]byte, error) { return nil, fs.ErrNotExist }
	denied := func(string) ([]byte, error) { return nil, errors.New("permission denied") }
	if text, unread := Conf(missing); text != "" || unread != "" {
		t.Errorf("no file: %q, unread %q, want an empty conf, read", text, unread)
	}
	if text, unread := Conf(denied); text != "" || unread != "permission denied" {
		t.Errorf("a refusal: %q, unread %q, want it unread with the reason", text, unread)
	}
}
