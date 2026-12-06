// Package identity renders the identity trailers D8 stamps on an agent's
// own commits and parses them back (7.2): the agent, its session, the item,
// the model and the config version, as git trailers.
package identity

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/identity/contract"
)

// Render is id's trailers, one "Key: value" line each in contract.Keys'
// order, a value it does not carry left out. A value is one line: a line
// break in it becomes a space, so a trailer never runs into the next.
func Render(id contract.Identity) string {
	var b strings.Builder
	for _, k := range contract.Keys() {
		v, _ := id.Get(k)
		v = strings.Join(strings.Fields(v), " ")
		if v == "" {
			continue
		}
		b.WriteString(k + ": " + v + "\n")
	}
	return b.String()
}

// Parse is the identity a commit message's trailers carry: the lines of its
// last paragraph, as git reads trailers, whose key is one of the five, the
// key matched as git matches one, whole and in any case. Other trailers
// around them are left alone, a key spelt otherwise is no identity key, and
// a key given twice keeps its first value.
func Parse(message string) contract.Identity {
	var id contract.Identity
	seen := map[string]bool{}
	for _, line := range lastParagraph(message) {
		key, v, ok := strings.Cut(line, ":")
		if !ok || key != strings.TrimSpace(key) {
			continue // not a trailer, or a continuation line
		}
		for _, k := range contract.Keys() {
			if strings.EqualFold(key, k) && !seen[k] {
				seen[k] = id.Set(k, strings.TrimSpace(v))
			}
		}
	}
	return id
}

// lastParagraph is the lines of message's last paragraph that holds any
// text: where git looks for trailers.
func lastParagraph(message string) []string {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	start := end
	for start > 0 && strings.TrimSpace(lines[start-1]) != "" {
		start--
	}
	return lines[start:end]
}
