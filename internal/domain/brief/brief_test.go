package brief

import (
	"strings"
	"testing"
)

// The message line counts the refused message as a person says it.
func TestOrdinals(t *testing.T) {
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 102: "102nd"} {
		if got := ordinal(n); got != want {
			t.Errorf("%d: %s", n, got)
		}
	}
}

// A brief with nothing but a name still says the ladder and how to send
// messages, and an unread log and NOW line are said to be unread.
func TestAThinBriefStillHasTheLadder(t *testing.T) {
	got := Render(Input{Agent: "scout-1a2b", Kind: "scout", MayAsk: true, LogErr: "no [runs]", NowErr: "x.md: gone", Inbound: "accept"})
	for _, want := range []string{"you are          scout-1a2b, scout", "the ladder", "log              unread: no [runs]", "left off         unread: x.md: gone", "messages         batch them"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "held") || strings.Contains(got, "AskUserQuestion") {
		t.Errorf("%s", got)
	}
	got = Render(Input{Agent: "a", Kind: "k", Log: "docs/runs/x.md", LogWhere: "acme/hq", Instructions: []Instruction{{Level: "kind", Path: "k.md", Err: "could not be read"}}})
	for _, want := range []string{"no NOW (a): line on the default branch yet", "--- kind instructions: k.md, unread: could not be read"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
}

// A clone that cannot fetch is in the brief, so an agent knows its
// roster and phase may be old.
func TestTheBriefSaysACloneCannotFetch(t *testing.T) {
	got := Render(Input{Agent: "a", Kind: "k", Lead: "hub", Sync: []string{"/x/acme has not fetched since 2026-10-23 16:18: git fetch: error: cannot lock ref"}})
	for _, want := range []string{"not synced", "/x/acme has not fetched since 2026-10-23", "may be old; tell hub."} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if got := Render(Input{Agent: "a", Kind: "k"}); strings.Contains(got, "not synced") {
		t.Errorf("a brief with nothing failed says so:\n%s", got)
	}
}

// A teammate is reached by skein send first, which goes by its inbox
// and so never meets a second session of the same name; SendMessage names
// the teammate with the ref ListAgents shows once it answers that two agents
// are named alike.
//
// What it costs when this fails: a fleet loses 20 to 30 sends a night to
// "2 agents are named hub", each a retry at full context.
func TestTheBriefSendsThroughSkeinFirstAndNamesTheRefOnACollision(t *testing.T) {
	got := Render(Input{Agent: "a", Kind: "k"})
	for _, want := range []string{"run `skein send <name> <text> --apply`", "by the teammate's inbox", "a second session of the same name never makes it ambiguous", "send to `<name> [ref]` with the ref ListAgents shows"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "just SendMessage it") {
		t.Errorf("the brief still tells a bare SendMessage first:\n%s", got)
	}
}

// A brief with a save ref names it and the one push that saves to it, which
// the repo's gate lets through, and never the flag that skips the gate; a
// brief with none says nothing of a save ref (G-520, #1914).
//
// What it costs when this fails: a stand-down the gate refuses has no push
// to make, and an agent skips the gate to save its work.
func TestTheBriefNamesTheSaveRefPush(t *testing.T) {
	t.Parallel()
	got := Render(Input{Agent: "builder-2", Kind: "builder", SaveRef: "refs/skein/save/builder-2"})
	for _, want := range []string{"save ref         a stand-down pushes your work to refs/skein/save/builder-2", "`git push origin HEAD:refs/skein/save/builder-2`", "push gate lets this ref through"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(strings.ToLower(got), "no-"+"verify") {
		t.Errorf("the brief names the flag that skips the gate:\n%s", got)
	}
	if got := Render(Input{Agent: "builder-2", Kind: "builder"}); strings.Contains(got, "save ref") {
		t.Errorf("a brief with no save ref names one:\n%s", got)
	}
}

// A project that tells no person says so in the brief, and one that tells
// one says nothing of it.
func TestTheBriefSaysNoPersonIsTold(t *testing.T) {
	t.Parallel()
	if got := Render(Input{Agent: "a", Kind: "k", NoPerson: true}); !strings.Contains(got, "notices          to a person: none, by skein.toml\n") {
		t.Errorf("no line:\n%s", got)
	}
	if got := Render(Input{Agent: "a", Kind: "k"}); strings.Contains(got, "to a person") {
		t.Errorf("a project that tells one:\n%s", got)
	}
}
