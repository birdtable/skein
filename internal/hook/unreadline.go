package hook

import (
	"regexp"
	"strings"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unreadLine is what the record says of a line unreadDeny refuses: the
// refusal's own words may quote the line, which no record holds.
const unreadLine = "the command can't be read"

// whyLen is how much of the reader's reason a refusal says: its longest
// reason, whose end is what to write instead, and not a line it quotes.
const whyLen = 400

// substitutionDoc finds a here-document opened inside $( ). It reads the
// text alone, since it is asked of a line the parser could not read.
var substitutionDoc = regexp.MustCompile("\\$\\([^()<`]*<<[^<]")

// messageByStdin is the way to hand git or gh a message of many lines with
// no substitution around its here-document.
const messageByStdin = ". For a commit message, run git commit -F - <<'EOF', then the text, then EOF on a line of its own;" +
	" for a pull request's body, the same with gh pr create --body-file -"

// shellOptions is the way to give a shell its options, for a line whose shell
// has one the reader does not know.
const shellOptions = ". For a shell, give each option apart and a name after -o as a word of its own, as bash -e -o pipefail -c 'the script'"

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
	out := "skein: this command can't be read, so nothing ran: " + clip(why, whyLen) +
		". Write it another way: close every quote and bracket; give each here-document a command and a line of its own, no quote after it, and its end word a line of its own; end lines with LF alone; leave out an option skein doesn't know; or put a long text or script in a file and pass or run the file"
	if strings.Contains(why, "a word of options") {
		out += shellOptions
	}
	// A here-document in backquotes is told by the parser's own words.
	if substitutionDoc.MatchString(in.Command) || strings.Contains(why, "in backquotes") {
		out += messageByStdin
	}
	return out
}
