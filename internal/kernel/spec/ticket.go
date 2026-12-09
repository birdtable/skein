package spec

import (
	"regexp"
	"strings"
)

// ticketURL is a GitHub issue's or pull request's url.
var ticketURL = regexp.MustCompile(`https://github\.com/([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9._-]+)/(?:issues|pull)/([1-9][0-9]{0,9})\b`)

// TicketOf is the ticket the first issue or pull request url in text
// names, owner/repo#123, or "" when it holds none. A note that only
// mentions #123 names no repo, and so no ticket: never guessed.
func TicketOf(text string) string {
	m := ticketURL.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2] + "#" + m[3]
}

// TicketRef is the ticket s names, owner/repo#123, whether s is its url or
// already that form, and false for anything else.
func TicketRef(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if m := ticketShort.FindStringSubmatch(s); m != nil {
		return s, true
	}
	if m := ticketURL.FindStringSubmatch(s); m != nil && ticketURL.FindString(s) == s {
		return m[1] + "/" + m[2] + "#" + m[3], true
	}
	return "", false
}

// ticketShort is owner/repo#123.
var ticketShort = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9._-]+)#([1-9][0-9]{0,9})$`)
