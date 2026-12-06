package read

import (
	"reflect"
	"strings"
	"testing"
)

const wokenRoster = `project = "acme"

[agents]
hub      = { kind = "lead" }
builder  = { kind = "builder" }
reviewer = { kind = "reviewer", start = "on-demand", woken_by = ["hub"] }
tester   = { kind = "reviewer", start = "on-demand", woken_by = ["hbu", "builder", "nobody-at-all"] }

[[agent]]
name     = "auditor"
start    = "on-demand"
woken_by = []
`

// A roster's woken_by is read for each agent that sets it, [agents] line
// and [[agent]] block alike, and one that sets none wakes for anyone. A
// name the roster lacks is refused at its line, suggesting the nearest
// agent where one is close, and stays out of the list, so the misspelt
// sender never wakes it. An empty list leaves only a person. A kind's
// woken_by is its file's top-level key, and a value that is no list of
// names is a finding that lets only a person wake the agent.
//
// What it costs when this fails: a typo in woken_by goes unseen and the
// lead it meant can never wake its reviewer, or a name nobody declared
// wakes it.
func TestWokenBy(t *testing.T) {
	t.Parallel()
	got, finds, err := RosterWokenBy("skein.toml", []byte(wokenRoster))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]WokenBy{
		"reviewer": {Names: []string{"hub"}, At: Source{Level: "agent", File: "skein.toml", Line: 6}, Set: true},
		"tester":   {Names: []string{"builder"}, At: Source{Level: "agent", File: "skein.toml", Line: 7}, Set: true},
		"auditor":  {Names: []string{}, At: Source{Level: "agent", File: "skein.toml", Line: 12}, Set: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read:\n got %+v\nwant %+v", got, want)
	}
	var texts []string
	for _, f := range finds {
		texts = append(texts, f.String())
	}
	if w := []string{
		`skein.toml:7: woken_by: "hbu" is no agent on the roster; did you mean "hub"?`,
		`skein.toml:7: woken_by: "nobody-at-all" is no agent on the roster`,
	}; !reflect.DeepEqual(texts, w) {
		t.Errorf("findings:\n got %q\nwant %q", texts, w)
	}
	for agent, c := range map[string]struct {
		from string
		ok   bool
	}{"reviewer": {"hub", true}, "tester": {"hbu", false}, "auditor": {"hub", false}, "builder": {"reviewer", true}} {
		if a := got[agent].Allows(c.from); a != c.ok {
			t.Errorf("%s woken by %s: %v, want %v", agent, c.from, a, c.ok)
		}
	}

	kind, finds, err := KindWokenBy("kinds/reviewer.toml", []byte("model = \"opus\"\nwoken_by = [\"hub\"]\n"))
	if err != nil || len(finds) != 0 || !reflect.DeepEqual(kind, WokenBy{Names: []string{"hub"}, At: Source{Level: "kind", File: "kinds/reviewer.toml", Line: 2}, Set: true}) {
		t.Errorf("kind: %+v %v %v", kind, finds, err)
	}
	if _, finds := CheckWokenBy(kind, []string{"lead"}); len(finds) != 1 || !strings.Contains(finds[0].Text, `"hub" is no agent`) {
		t.Errorf("kind held to a roster without hub: %v", finds)
	}
	bad, finds, err := KindWokenBy("kinds/reviewer.toml", []byte("woken_by = \"hub\"\n"))
	if err != nil || len(finds) != 1 || !bad.Set || len(bad.Names) != 0 || bad.Allows("hub") {
		t.Errorf("a string, not a list: %+v %v %v", bad, finds, err)
	}
}
