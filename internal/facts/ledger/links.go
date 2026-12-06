package ledger

import (
	"regexp"
	"strings"

	"github.com/birdtable/skein/internal/kernel/redact"
)

// MaxLinks is how many references one close records.
const MaxLinks = 20

// A reference is a url, or an issue or pull request number: #123, or
// owner/repo#123.
var reference = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `)\]]+|(?:[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9._-]+)?#[1-9][0-9]{0,9}\b`)

// Links are the references in text, in the order they first appear, none
// twice, redacted, at most MaxLinks: only references, never the
// answer's words. A url's trailing punctuation is a sentence's.
func Links(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range reference.FindAllString(text, -1) {
		m = strings.TrimRight(m, ".,;:!?")
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, redact.Shapes().String(m))
		if len(out) == MaxLinks {
			break
		}
	}
	return out
}
