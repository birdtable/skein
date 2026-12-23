package hook

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unreadLine is what the record says of a line unreadDeny refuses: the
// refusal's own words may quote the line, which no record holds.
const unreadLine = "the command can't be read"

// unreadDeny is why in is refused as a shell line, Bash's or Monitor's, that
// can't be read, with how to write it, and "" for any other call. It is asked
// before every guard.
func unreadDeny(in spec.Event) string {
	if !guard.ReadsLine(in.Tool) {
		return ""
	}
	_, err := gate.Judged(in.Command)
	if err == nil {
		return ""
	}
	why := strings.TrimPrefix(err.Error(), gate.ErrUnparsed.Error()+": ")
	return "skein: this command can't be read, so nothing ran: " + clip(why, HeadLen) +
		". Write it another way: close every quote and bracket; give each here-document a command and a line of its own, no quote after it, and its end word a line of its own; end lines with LF alone; leave out an option skein doesn't know; or put a long script in a file and run the file"
}
