// Package tags reads [rules.irreversible]'s tags and matches a tool call
// against them (D6, ruling 43). A tag is one of three forms:
//
//	bash:git push*      a Bash command line
//	mcp:mail/send       an MCP tool, the runtime's mcp__mail__send
//	tool:Write          any other tool, by the name the runtime gives it
//
// A trailing * makes the rest a prefix; without it the whole must match.
// No tag is built in: a roster that names none gates nothing.
package tags

import (
	"errors"
	"fmt"
	"strings"
)

// Kind is which of a tool call's names a tag is matched against.
type Kind int

// The three forms of a tag, by its prefix.
const (
	Bash Kind = iota + 1 // bash:, the command line of a Bash call
	MCP                  // mcp:server/tool, the runtime's mcp__server__tool
	Tool                 // tool:, a tool's own name
)

// Tag is one parsed irreversible tag.
type Tag struct {
	Kind Kind
	// Text is the tag as written, for the line that says what held a call.
	Text string
	// want is what a call's name or line is compared with; prefix says
	// whether a trailing * made it a prefix.
	want   string
	prefix bool
}

// ErrTag is the error every tag that can't be read wraps, so check can
// say which tag in the list it was.
var ErrTag = errors.New("an irreversible tag")

// Parse reads one tag. A tag with no known prefix, nothing after its
// prefix, a * anywhere but the end, or an mcp: tag that is not
// server/tool is an error: a tag that parses to nothing would gate
// nothing while the roster says it gates something.
func Parse(s string) (Tag, error) {
	text := strings.TrimSpace(s)
	kind, rest, ok := split(text)
	if !ok {
		return Tag{}, fmt.Errorf("%w %q: has none of the prefixes bash, mcp and tool", ErrTag, s)
	}
	rest = strings.TrimSpace(rest)
	want, prefix := strings.CutSuffix(rest, "*")
	switch {
	case rest == "":
		return Tag{}, fmt.Errorf("%w %q: names nothing after its prefix", ErrTag, s)
	case strings.Contains(want, "*"):
		return Tag{}, fmt.Errorf("%w %q: a * is only read at the end", ErrTag, s)
	}
	if kind == MCP {
		server, tool, found := strings.Cut(want, "/")
		if !found || server == "" || (tool == "" && !prefix) || strings.Contains(tool, "/") {
			return Tag{}, fmt.Errorf("%w %q: an mcp: tag is server/tool, or server/* for every tool of one server", ErrTag, s)
		}
		want = "mcp__" + server + "__" + tool
	}
	return Tag{Kind: kind, Text: text, want: want, prefix: prefix}, nil
}

// ParseAll reads every tag in list, and every one that can't be read is
// in the error, each naming itself.
func ParseAll(list []string) ([]Tag, error) {
	out := make([]Tag, 0, len(list))
	var errs []error
	for _, s := range list {
		t, err := Parse(s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, t)
	}
	return out, errors.Join(errs...)
}

// split reads a tag's prefix.
func split(s string) (Kind, string, bool) {
	for _, p := range []struct {
		prefix string
		kind   Kind
	}{{"bash:", Bash}, {"mcp:", MCP}, {"tool:", Tool}} {
		if rest, ok := strings.CutPrefix(s, p.prefix); ok {
			return p.kind, rest, true
		}
	}
	return 0, "", false
}

// Match is whether t holds a call of tool, the runtime's name for it (Bash,
// mcp__mail__send, Write), whose command line is line when tool is Bash.
// A bash: tag matches only Bash's line, an mcp: tag only an mcp__ name,
// and a tool: tag any other name; none matches a part of a name.
func (t Tag) Match(tool, line string) bool {
	var got string
	switch {
	case t.Kind == Bash && tool == "Bash":
		got = strings.TrimSpace(line)
	case t.Kind == MCP && strings.HasPrefix(tool, "mcp__"):
		got = tool
	case t.Kind == Tool && tool != "Bash" && !strings.HasPrefix(tool, "mcp__"):
		got = tool
	default:
		return false
	}
	if t.prefix {
		return strings.HasPrefix(got, t.want)
	}
	return got == t.want
}

// Held is the first of list that holds the call, and false when none does.
func Held(list []Tag, tool, line string) (Tag, bool) {
	for _, t := range list {
		if t.Match(tool, line) {
			return t, true
		}
	}
	return Tag{}, false
}
