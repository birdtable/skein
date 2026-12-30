package spec_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The line a relink types holds the link's name only for a Claude Code that
// takes one, and is bare for a later one and for a version not read.
//
// What it costs when this fails: the name reaches the agent as a message,
// which spends a turn on it, and the session stays unlinked.
func TestTheLineIsBareWhereTheNameWouldBeAMessage(t *testing.T) {
	t.Parallel()
	for version, named := range map[string]bool{"2.1.346": true, "2.0.999": true, "1.9.0": true, "2.1.347": false, "2.1.355": false, "2.2.0": false, "3.0.1": false, "": false, "2.1": false, "2.1.x": false} {
		want := "/remote-control"
		if named {
			want += " acme · hub"
		}
		if got := spec.RemoteControlCommand("acme", "hub", version); got != want {
			t.Errorf("version %q: %q, want %q", version, got, want)
		}
	}
}

// A pane is read as a Remote Control dialog only where the dialog's own
// choices stand on lines of their own near its foot, and Enter's choice is
// known only from the cursor.
//
// What it costs when this fails: skein presses Enter on Disconnect or on a
// question about a person's account, or types into an open dialog.
func TestAPaneIsReadByItsDialogsOwnChoices(t *testing.T) {
	t.Parallel()
	enable := "Remote Control\n│ ❯ 1. Enable Remote Control │\n│   2. Never mind            │\n"
	for _, c := range []struct {
		name, pane string
		want       spec.RemoteScreen
	}{
		{"a prompt", "> \n", spec.RemoteNothing},
		{"nothing", "", spec.RemoteNothing},
		{"enable, in a box", enable, spec.RemoteEnable},
		{"enable, on Never mind", "  1. Enable Remote Control\n❯ 2. Never mind\n", spec.RemoteElsewhere},
		{"enable, no cursor", "  1. Enable Remote Control\n  2. Never mind\n", spec.RemoteElsewhere},
		{"the linked panel", "  Disconnect this session\n  Show QR code\n❯ Continue\n", spec.RemotePanel},
		{"the linked panel, on Disconnect", "❯ Disconnect this session\n  Continue\n", spec.RemoteElsewhere},
		{"another account's dialog", "This session belongs to another account\n❯ 1. Copy to second and continue\n", spec.RemoteAccount},
		{"the same, its title and its copy broken by a narrow pane", "This session belongs to another\naccount\n  1. Copy to a long account name\n     and continue\n❯ 2. Change login\n", spec.RemoteAccount},
		{"the same, only its last choice in sight", "❯ 4. Continue, and don't ask again for second\n", spec.RemoteAccount},
		{"a permission's own choice", "❯ 2. Yes, and don't ask again for this tool\n", spec.RemoteNothing},
		{"the answer a turn ends on", "This session belongs to another account, so nothing was sent. Send a message to choose which account to use.\n> \n", spec.RemoteNothing},
		{"a sentence with the words", "I will pick Enable Remote Control and not Never mind\n> \n", spec.RemoteNothing},
		{"a dialog quoted far above", enable + strings.Repeat("a line of the talk\n", spec.RemoteScreenLines) + "> \n", spec.RemoteNothing},
	} {
		if got := spec.RemoteScreenOf(c.pane); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
