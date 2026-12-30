package spec

import (
	"regexp"
	"strconv"
	"strings"
)

// remoteLine is Claude Code's own line that links a running session to
// Remote Control.
const remoteLine = "/remote-control"

// remoteBareSince is the first Claude Code that takes what follows
// /remote-control as a message to Claude, and no longer as the link's name
// (its changelog, 2.1.347).
var remoteBareSince = [3]int{2, 1, 347} //nolint:gochecknoglobals // a version, read only

// RemoteNamed is whether a session of Claude Code version takes the link's
// name after /remote-control. A version not read is not known to, so
// nothing is typed that could reach the agent as a message (R5).
func RemoteNamed(version string) bool {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) != 3 {
		return false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		if n != remoteBareSince[i] {
			return n < remoteBareSince[i]
		}
	}
	return false
}

// RemoteControlCommand is what is typed into agent's running session, of
// Claude Code version, to link it to Remote Control again after a switch of
// account dropped the link. Where the version takes a name it is the one the
// start gave (RemoteName); else the line is bare, and the link comes back
// under the session's own name, without the project.
func RemoteControlCommand(project, agent, version string) string {
	if RemoteNamed(version) {
		return remoteLine + " " + RemoteName(project, agent)
	}
	return remoteLine
}

// A RemoteScreen is what a session's pane shows of Remote Control.
type RemoteScreen int

const (
	// RemoteNothing is a pane with no dialog of Remote Control's.
	RemoteNothing RemoteScreen = iota
	// RemotePanel is the panel of a session already linked, its cursor on
	// Continue, which Enter takes.
	RemotePanel
	// RemoteEnable is the dialog that asks whether to turn it on, its
	// cursor on "Enable Remote Control", which Enter takes.
	RemoteEnable
	// RemoteElsewhere is either of them with its cursor on another choice,
	// or none seen: Enter could disconnect the session or decline the link.
	RemoteElsewhere
	// RemoteAccount is the dialog on a session that belongs to another
	// account. Its answer is a person's, never skein's.
	RemoteAccount
)

// RemoteScreenLines is how many of a pane's last lines with text a dialog is
// looked for in: a dialog is drawn at the foot of the pane, and a
// conversation above it may quote its words.
const RemoteScreenLines = 16

// The words of the dialogs, as Claude Code draws them.
const (
	remoteEnable     = "Enable Remote Control"
	remoteNever      = "Never mind"
	remoteDisconnect = "Disconnect this session"
	remoteContinue   = "Continue"
	remoteAccount    = "This session belongs to another account"
	remoteCopyTo     = "Copy to "
	remoteKeepOn     = "Continue, and don't ask again"
	remoteLogin      = "Change login"
)

// choice is a line of a dialog's list: its cursor, where it has one, its
// number, where it has one, and its words.
var choice = regexp.MustCompile(`^[\s│|]*([❯>]?)\s*(?:\d+\.\s*)?(.*?)[\s│|]*$`)

// RemoteScreenOf reads screen, what a session's pane shows, for a dialog
// that answers /remote-control. The words count only as a dialog's own
// choices, each on a line of its own, never inside a sentence.
func RemoteScreenOf(screen string) RemoteScreen {
	var last []string
	for l := range strings.Lines(screen) {
		if l = strings.TrimSpace(l); l != "" {
			last = append(last, l)
		}
	}
	last = last[max(0, len(last)-RemoteScreenLines):]
	at, seen, account := "", map[string]bool{}, false
	for _, l := range last {
		m := choice.FindStringSubmatch(l)
		words := m[2]
		switch {
		case words == remoteAccount: // a title alone: the answer a turn ends on goes on after these words
			account = true
		case strings.HasPrefix(words, remoteCopyTo) && strings.HasSuffix(words, " and continue"):
			return RemoteAccount
		case strings.HasPrefix(words, remoteKeepOn), words == remoteLogin: // its other choices, where a narrow pane broke the two above
			return RemoteAccount
		case words == remoteEnable || words == remoteNever || words == remoteDisconnect || words == remoteContinue:
			seen[words] = true
			if m[1] != "" {
				at = words
			}
		}
	}
	enable, panel := seen[remoteEnable] && seen[remoteNever], seen[remoteDisconnect] && seen[remoteContinue]
	switch {
	case enable && at == remoteEnable:
		return RemoteEnable
	case panel && at == remoteContinue:
		return RemotePanel
	case enable || panel:
		return RemoteElsewhere
	case account:
		return RemoteAccount
	}
	return RemoteNothing
}
