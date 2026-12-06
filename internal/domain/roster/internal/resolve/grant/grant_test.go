package grant

import (
	"slices"
	"strings"
	"testing"
)

func entries(level, file string, line int, vs ...string) []Entry {
	out := make([]Entry, len(vs))
	for i, v := range vs {
		out[i] = Entry{V: v, Level: level, File: file, Line: line + i}
	}
	return out
}

func vals(es []Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.V
	}
	return out
}

// With no ceiling a grant key merges as it does today: the most specific
// level that sets the list replaces it whole, and a level that leaves it
// out changes nothing.
//
// What it costs when this fails: every roster that sets allow at two levels
// gets a different list on the release that brings ceilings, with no line
// in it changed.
func TestWithNoCeilingTheMostSpecificListWins(t *testing.T) {
	t.Parallel()
	ls := []Layer{
		{Level: "project", Set: true, Entries: entries("project", "skein.toml", 4, "Bash(git status)", "Read")},
		{Level: "kind", Set: true, Entries: entries("kind", "kinds/builder.toml", 2, "Bash(go test:*)")},
		{Level: "agent"},
	}
	got, finds := Merge("allow", ls)
	if !slices.Equal(vals(got), []string{"Bash(go test:*)"}) || finds != nil {
		t.Errorf("got %v, findings %v", vals(got), finds)
	}
	ls[1].Entries = nil
	if got, _ := Merge("allow", ls); len(got) != 0 {
		t.Errorf("an empty list the kind wrote is still its list: %v", vals(got))
	}
}

// With a ceiling, a more specific level's entry outside it is refused, the
// finding naming the entry's line and the ceiling's, and left out of the
// list; an entry within it stays. The ceiling binds only the levels below
// the one that wrote it.
//
// What it costs when this fails: a kind's or an agent's file grants a tool
// the project's ceiling keeps from every agent, and nothing says so.
func TestAnEntryOutsideTheCeilingIsRefusedNamingBothLines(t *testing.T) {
	t.Parallel()
	ls := []Layer{
		{Level: "project", Set: true, Entries: entries("project", "skein.toml", 4, "Edit"),
			Ceiling: &Ceiling{Level: "project", File: "skein.toml", Line: 9, Allows: []string{"Bash(go test:*)", "Read", "Edit"}}},
		{Level: "agent", Set: true, Entries: entries("agent", "agents/builder-2.toml", 3, "Bash(go test ./...)", "Bash(git push:*)", "Read")},
	}
	got, finds := Merge("allow", ls)
	if !slices.Equal(vals(got), []string{"Bash(go test ./...)", "Read"}) {
		t.Errorf("the list within the ceiling: %v", vals(got))
	}
	if len(finds) != 1 {
		t.Fatalf("want one finding, got %v", finds)
	}
	f := finds[0].Text
	for _, want := range []string{"agents/builder-2.toml:4", "skein.toml:9", `"Bash(git push:*)"`, "allow_ceiling", "project"} {
		if !strings.Contains(f, want) {
			t.Errorf("the finding does not say %s: %s", want, f)
		}
	}
	// The project's own list is not held to its own ceiling.
	ls[0].Ceiling.Allows = []string{"Read"}
	ls = ls[:1]
	if got, finds := Merge("allow", ls); !slices.Equal(vals(got), []string{"Edit"}) || finds != nil {
		t.Errorf("a level's own list: %v, %v", vals(got), finds)
	}
	// An empty ceiling allows nothing below it.
	ls = append(ls, Layer{Level: "kind", Set: true, Entries: entries("kind", "kinds/builder.toml", 1, "Read")})
	ls[0].Ceiling.Allows = nil
	if got, finds := Merge("allow", ls); len(got) != 0 || len(finds) != 1 || !strings.Contains(finds[0].Text, "sets to nothing") {
		t.Errorf("an empty ceiling: %v, %v", vals(got), finds)
	}
}

// What a ceiling entry covers: itself; a tool's name, every rule of the
// tool; Tool(prefix:*), the tool's rules starting with prefix; a value
// ending in *, the values it starts. Nothing else.
//
// What it costs when this fails: a ceiling of Bash(go test:*) lets
// Bash(git push) through, or a ceiling of Bash refuses Bash(ls).
func TestWhatACeilingEntryCovers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		c, v string
		want bool
	}{
		{"Read", "Read", true},
		{"Bash", "Bash(git push:*)", true},
		{"Bash(go test:*)", "Bash(go test ./...)", true},
		{"Bash(go test:*)", "Bash(go test:*)", true},
		{"Bash(go test:*)", "Bash(git push)", false},
		{"Bash(go test:*)", "Bash", false},
		{"Bash(go test ./...)", "Bash(go test:*)", false},
		{"Read", "Edit", false},
		{"Read", "Read(/etc/*)", true},
		{"github*", "github-read", true},
		{"/w/shared/*", "/w/shared/docs", true},
		{"/w/shared/*", "/w/other", false},
		{"Bash(*", "Bash(rm -rf /)", false},
	} {
		if got := Covers(tc.c, tc.v); got != tc.want {
			t.Errorf("Covers(%q, %q) = %v, want %v", tc.c, tc.v, got, tc.want)
		}
	}
	if CeilingKey("allow") != "allow_ceiling" {
		t.Error(CeilingKey("allow"))
	}
}
