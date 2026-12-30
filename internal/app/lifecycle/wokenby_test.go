package lifecycle

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

const wokenRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 3

[agents]
lead     = { kind = "builder", repo = "me/tidy" }
builder  = { kind = "builder", repo = "me/tidy" }
reviewer = { kind = "builder", repo = "me/tidy", start = "on-demand", woken_by = %s }
`

func wokenFile(by string) []byte { return []byte(strings.Replace(wokenRoster, "%s", by, 1)) }

// A sender woken_by leaves out is refused with the names that may and the
// line that says so; a person, a listed agent, a sender of an unset list and
// a note to a target that runs pass.
//
// What it costs when this fails: any agent wakes an on-demand reviewer, a
// session's cost spent on a review nobody asked for; or a refusal names
// nobody and the sender cannot tell whom to ask.
func TestWokenByRefusal(t *testing.T) {
	t.Parallel()
	listed := wokenFile(`["lead"]`)
	refuse := func(src []byte, from string, running func() bool) string {
		return WokenByRefusal(src, "skein.toml", from, "reviewer", running)
	}
	why := refuse(listed, "builder", nil)
	if !strings.Contains(why, "lead") || !strings.Contains(why, "woken_by") || !strings.Contains(why, "skein.toml:9") {
		t.Errorf("builder's wake: %q", why)
	}
	for name, c := range map[string]struct {
		src  []byte
		from string
	}{
		"a listed agent":              {listed, "lead"},
		"a person":                    {listed, roster.Operator},
		"an unset list":               {[]byte(strings.Replace(string(listed), `, woken_by = ["lead"]`, "", 1)), "builder"},
		"a roster that does not read": {[]byte("= ="), "builder"},
	} {
		if w := refuse(c.src, c.from, nil); w != "" {
			t.Errorf("%s was refused: %q", name, w)
		}
	}
	if w := refuse(listed, "builder", func() bool { return true }); w != "" {
		t.Errorf("a target that runs is sent a message, and was refused: %q", w)
	}
	if w := refuse(listed, "lead", func() bool { t.Error("running asked of a sender the list allows"); return false }); w != "" {
		t.Errorf("lead: %q", w)
	}
	if w := refuse(wokenFile(`[]`), "lead", nil); !strings.Contains(w, "only a person") {
		t.Errorf("an empty list: %q", w)
	}
}
