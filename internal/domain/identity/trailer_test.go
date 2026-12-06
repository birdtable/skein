package identity

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/identity/contract"
)

// Render gives the five identity trailers in a fixed order, and Parse reads
// them back from a commit message with other trailers around them: the keys
// whole in any case, as git matches them, only in the last paragraph, a key
// spelt otherwise ignored, and a key given twice keeping its first value.
//
// What it costs when this fails: the artifacts feeder credits a commit to
// the wrong agent or session, or to none, or a misspelt trailer an agent
// typed by hand passes for skein's.
func TestTrailers(t *testing.T) {
	t.Parallel()
	id := contract.Identity{Agent: "builder-2", Session: "0f3a9c1d-77b2-4c1e-9a30-5d2b8e6f1a42", Item: "#42", Model: "claude-opus-5-5", Config: "c7"}
	const rendered = "Skein-Agent: builder-2\n" +
		"Skein-Session: 0f3a9c1d-77b2-4c1e-9a30-5d2b8e6f1a42\n" +
		"Skein-Item: #42\n" +
		"Skein-Model: claude-opus-5-5\n" +
		"Skein-Config: c7\n"
	if got := Render(id); got != rendered {
		t.Errorf("Render:\n%s\nwant\n%s", got, rendered)
	}
	if got := Render(contract.Identity{Agent: "builder-2", Item: "a line\nbroken"}); got != "Skein-Agent: builder-2\nSkein-Item: a line broken\n" {
		t.Errorf("Render leaves out what it lacks and keeps a value to one line: %q", got)
	}

	message := "Read the roster's protected paths\n\n" +
		"Skein-Item: not a trailer, in the body\n\n" +
		"Refs: #41\n" +
		rendered +
		"Co-Authored-By: someone <someone@example.com>\n"
	if got := Parse(message); got != id {
		t.Errorf("Parse of a message with other trailers around them: %+v, want %+v", got, id)
	}
	if got := Parse(Render(id)); got != id {
		t.Errorf("Parse(Render(id)) = %+v, want %+v", got, id)
	}

	for _, c := range []struct {
		name, message string
		want          contract.Identity
	}{
		{"a misspelt key", "fix\n\nSkein-Agnet: builder-2\nSkein-Model: claude-opus-5-5\n", contract.Identity{Model: "claude-opus-5-5"}},
		{"a key with a suffix", "fix\n\nSkein-Agents: builder-2\n", contract.Identity{}},
		{"a key in another case", "fix\n\nskein-agent: builder-2\n", contract.Identity{Agent: "builder-2"}},
		{"a key twice", "fix\n\nSkein-Agent: builder-2\nSkein-Agent: hub\n", contract.Identity{Agent: "builder-2"}},
		{"only in the body", "fix\n\nSkein-Agent: builder-2\n\nThe body goes on.\n", contract.Identity{}},
		{"an indented line", "fix\n\nRefs: #41\n Skein-Agent: builder-2\n", contract.Identity{}},
		{"CRLF lines", "fix\r\n\r\nSkein-Agent: builder-2\r\nSkein-Item: #42\r\n", contract.Identity{Agent: "builder-2", Item: "#42"}},
		{"no message", "", contract.Identity{}},
	} {
		if got := Parse(c.message); got != c.want {
			t.Errorf("%s: Parse = %+v, want %+v", c.name, got, c.want)
		}
	}
}
