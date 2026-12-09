package brief

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// long is n lines of rules, each with a two-byte rune, so a count in bytes
// and a count in characters differ.
func long(n int) string { return strings.Repeat("é long line of rules\n", n) }

// fixtures are the briefs the package and its callers pin, each by name:
// the thin ones, a whole one, and every way the cut takes text away. Their
// text is held in testdata/<name>.golden, written by Render as it stood
// before Capped, so the same inputs give the same text, byte for byte.
var fixtures = []struct {
	name string
	in   Input
}{
	{"thin", Input{Agent: "scout-1a2b", Kind: "scout", MayAsk: true, LogErr: "no [runs]", NowErr: "x.md: gone", Inbound: "accept"}},
	{"unread-instruction", Input{Agent: "a", Kind: "k", Log: "docs/runs/x.md", LogWhere: "acme/hq",
		Instructions: []Instruction{{Level: "kind", Path: "k.md", Err: "could not be read"}}}},
	{"not-synced", Input{Agent: "a", Kind: "k", Lead: "hub", Sync: []string{"/x/acme has not fetched since 2026-10-23 16:18: git fetch: error: cannot lock ref"}}},
	{"whole", Input{Agent: "builder-2", Kind: "builder", Team: "shop", Chain: []string{"shop-lead", "hub", "operator"},
		Reports: []string{"scout-1"}, Summary: "tickets for the shop", Card: "agents/builder-2.md",
		Phase: "building, since 2026-10-21", PhaseAllows: "starts any; pushes to any", MayAsk: false,
		Worktree: "/w/builder-2", Branch: "skein/builder-2", AddDirs: []string{"/w/hq"}, Scratch: "/s/builder-2",
		LogWhere: "acme/hq on its default branch", Log: "docs/runs/2026-11-01.md", LogNote: "read from a fetch of 2 hours ago",
		Now: "NOW (builder-2): 02:50Z #12 PR #34", Inbound: "hold", MessageMax: 6, MessageWindow: 10 * time.Minute, MessageCeiling: 30, Lead: "shop-lead",
		Instructions: []Instruction{
			{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: "# This machine\nbox, 64 GB\n"},
			{Level: "project", Path: "skein.md", File: "/f/skein.md", Text: "# The acme fleet\n"},
		}}},
	{"cut-mid-file-with-more", Input{Agent: "builder-2", Kind: "builder", Chain: []string{"shop-lead", "hub", "operator"}, MayAsk: true, Lead: "shop-lead",
		Instructions: []Instruction{
			{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: "short\n"},
			{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: long(900)},
			{Level: "agent", Path: "agents/builder-2.md", File: "/f/agents/builder-2.md", Text: "never shown"},
		}}},
	{"cut-last-file", Input{Agent: "builder-2", Kind: "builder", Chain: []string{"shop-lead", "hub", "operator"}, MayAsk: true, Lead: "shop-lead",
		Instructions: []Instruction{
			{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: long(900)},
		}}},
	{"summary-cut", Input{Agent: "builder-2", Kind: "builder", Chain: []string{"hub"}, Summary: strings.Repeat("a rule of the card. ", 40), Card: "agents/builder-2.md",
		Instructions: []Instruction{{Level: "agent", Path: "agents/builder-2.md", File: "/f/agents/builder-2.md", Text: "do the thing\n"}}}},
	{"fixed-past-the-cap", Input{Agent: "builder-2", Kind: "builder", Chain: []string{"hub"}, Lead: "hub",
		Sync: []string{"/x/acme " + strings.Repeat("ê", 3000), "/x/shop " + strings.Repeat("ê", 3000), "/x/hq " + strings.Repeat("ê", 3000)},
		Instructions: []Instruction{
			{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: "short\n"},
			{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: "rules\n"},
		}}},
	{"room-for-the-note-only", Input{Agent: "builder-2", Kind: "builder", Chain: []string{"hub"}, Lead: "hub",
		Sync: []string{"/x/acme " + strings.Repeat("ê", 8186)},
		Instructions: []Instruction{
			{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: long(20)},
			{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: "rules\n"},
		}}},
	{"no-room-for-the-note", Input{Agent: "builder-2", Kind: "builder", Chain: []string{"hub"}, Lead: "hub",
		Sync: []string{"/x/acme " + strings.Repeat("ê", 8250)},
		Instructions: []Instruction{
			{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: long(20)},
		}}},
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name+".golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll("testdata", 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p) //nolint:gosec // the package's own testdata
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s: the text is not the one Render gave before Capped (%d bytes, want %d)", name, len(got), len(want))
	}
}

// Every fixture's text, from Render and from Capped at Max, is the text
// Render gave before Capped was added: the move to Capped changes no brief.
//
// What it costs when this fails: an agent's brief changes words or loses a
// line with nothing in the change that says so.
func TestFixturesKeepTheirText(t *testing.T) {
	for _, f := range fixtures {
		golden(t, f.name, Render(f.in))
		if c := Capped(f.in, Max); c.Text != Render(f.in) {
			t.Errorf("%s: Capped at Max is not Render's text", f.name)
		}
	}
}

// fixture is the named fixture's input.
func fixture(t *testing.T, name string) Input {
	t.Helper()
	for _, f := range fixtures {
		if f.name == name {
			return f.in
		}
	}
	t.Fatalf("no fixture %q", name)
	return Input{}
}

// keptOf is the part of an instruction file's text that the brief carries,
// read off the text: from its heading to the cut note.
func keptOf(t *testing.T, text, path string) string {
	t.Helper()
	head := "\n--- " + "kind instructions: " + path + "\n"
	_, rest, ok := strings.Cut(text, head)
	kept, _, ok2 := strings.Cut(rest, "\n[cut: ")
	if !ok || !ok2 {
		t.Fatalf("no cut of %s in the text", path)
	}
	return kept
}

// wholeBytes is an instruction file's heading and text, in bytes.
func wholeBytes(in Instruction) int {
	return len("\n--- "+in.Level+" instructions: "+in.Path+"\n") + len(strings.TrimRight(in.Text, "\n")+"\n")
}

// Dropped lists what the cut took out of each fixture, in the order it was
// taken: the summary, the fixed lines, then each instruction file, a cut
// one with how much of it and where to read it, and each one after it
// whole. Its bytes are counted off the text, not off the cut. A brief that
// fits drops nothing.
//
// What it costs when this fails: a caller says Claude's cap removed
// nothing when it took a file, or names the wrong file, or the wrong size.
func TestDroppedSaysWhatTheCutTookOut(t *testing.T) {
	for _, name := range []string{"thin", "unread-instruction", "not-synced", "whole"} {
		if d := Capped(fixture(t, name), Max).Dropped; len(d) != 0 {
			t.Errorf("%s fits, and dropped %v", name, d)
		}
	}

	sum := fixture(t, "summary-cut").Summary
	cases := map[string][]Dropped{
		"summary-cut": {{PartSummary, len(sum) - len(string([]rune(sum)[:SummaryMax-1])), "over the 400 characters a summary may carry; the card holds it whole"}},
	}

	in := fixture(t, "cut-last-file")
	text := Render(in)
	body := strings.TrimRight(in.Instructions[0].Text, "\n") + "\n"
	kept := keptOf(t, text, "kinds/builder.md")
	n := len([]rune(body)) - len([]rune(kept))
	if !strings.Contains(text, fmt.Sprintf("[cut: %d more characters of kinds/builder.md", n)) {
		t.Fatalf("the cut note does not say %d more characters:\n%s", n, text[len(text)-120:])
	}
	cases["cut-last-file"] = []Dropped{{"kind instructions: kinds/builder.md", len(body) - len(kept), fmt.Sprintf("cut at the cap: %d more characters; read /f/kinds/builder.md", n)}}

	in = fixture(t, "cut-mid-file-with-more")
	kept = keptOf(t, Render(in), "kinds/builder.md")
	n = len([]rune(body)) - len([]rune(kept))
	cases["cut-mid-file-with-more"] = []Dropped{
		{"kind instructions: kinds/builder.md", len(body) - len(kept), fmt.Sprintf("cut at the cap: %d more characters; read /f/kinds/builder.md", n)},
		{"agent instructions: agents/builder-2.md", wholeBytes(in.Instructions[2]), "no room after kinds/builder.md was cut"},
	}

	in = fixture(t, "fixed-past-the-cap")
	bare := in
	bare.Instructions = nil
	cases["fixed-past-the-cap"] = []Dropped{
		{PartFixed, len(Capped(bare, 1<<30).Text) - len(Render(in)), "the fixed lines pass the cap of 9500 characters; their end is cut"},
		{"machine instructions: machine.md", wholeBytes(in.Instructions[0]), "no room: the fixed lines fill the cap"},
		{"kind instructions: kinds/builder.md", wholeBytes(in.Instructions[1]), "no room: the fixed lines fill the cap"},
	}

	in = fixture(t, "room-for-the-note-only")
	cases["room-for-the-note-only"] = []Dropped{
		{"machine instructions: machine.md", wholeBytes(in.Instructions[0]), "no room for any of it at the cap; the cut note names /c/machine.md"},
		{"kind instructions: kinds/builder.md", wholeBytes(in.Instructions[1]), "no room after machine.md was cut"},
	}
	in = fixture(t, "no-room-for-the-note")
	cases["no-room-for-the-note"] = []Dropped{
		{"machine instructions: machine.md", wholeBytes(in.Instructions[0]), "no room at the cap, not even for the cut note"},
	}

	for name, want := range cases {
		got := Capped(fixture(t, name), Max).Dropped
		if !slices.Equal(got, want) {
			t.Errorf("%s dropped:\n%v\nwant:\n%v", name, got, want)
		}
	}
}

// Dropped is in the order the cut took each part, not by size: here the
// big cut file comes before the small one after it, and the fixed lines
// before the two small files.
//
// What it costs when this fails: a caller that reads the first entry as
// where the brief was cut names the wrong file.
func TestDroppedIsInCutOrder(t *testing.T) {
	for name, want := range map[string][]string{
		"cut-mid-file-with-more": {"kind instructions: kinds/builder.md", "agent instructions: agents/builder-2.md"},
		"fixed-past-the-cap":     {PartFixed, "machine instructions: machine.md", "kind instructions: kinds/builder.md"},
	} {
		var got []string
		for _, d := range Capped(fixture(t, name), Max).Dropped {
			got = append(got, d.Part)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: dropped in the order %q, want the cut's order %q", name, got, want)
		}
	}
}

// Capped keeps to the cap it is given, not only to Max, and says what a
// smaller cap took that Max did not.
//
// What it costs when this fails: a runtime with a smaller cap than
// Claude's gets a brief past it, or a list that says nothing was cut.
func TestCappedKeepsToItsCap(t *testing.T) {
	in := fixture(t, "whole")
	for _, limit := range []int{2000, 1000, 100} {
		c := Capped(in, limit)
		if n := utf8.RuneCountInString(c.Text); n > limit {
			t.Errorf("cap %d: %d characters", limit, n)
		}
		if len(c.Dropped) == 0 {
			t.Errorf("cap %d: the brief was cut and nothing is listed as dropped", limit)
		}
	}
}
