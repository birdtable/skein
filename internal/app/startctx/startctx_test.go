package startctx

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// runtimeParts is a runtime that says what it was given.
type runtimeParts []spec.ContextPart

func (r runtimeParts) StartContext(spec.SettingsSpec) []spec.ContextPart { return r }

// A start context is read part by part: skein's brief and skills by what
// they add, the runtime's own parts as it says them, each in tokens over
// chars_per_token. A part that can't be read prints unread, never 0, and the
// total says the start context is more than it counts. The keys that cut
// what is on are named, and a part already cut to nothing is not (#2649).
//
// What it costs when this fails: an unread part reads as nothing, so the
// start context looks smaller than it is, or the roster is told to cut what
// it already cut.
func TestAStartContextReadsByPartAndUnreadIsNeverZero(t *testing.T) {
	t.Parallel()
	in := In{Agent: "acme/builder-2", Brief: strings.Repeat("b", 400), CharsPerToken: 4,
		Skills: map[string]string{"standdown": "---\nname: standdown\ndescription: Stand down\n---\nbody that is not listed\n"},
		Runtime: runtimeParts{
			{Name: "skills in the config home", Read: true, Bytes: 40, Items: []string{"review", "deck (off)"}, Cut: "skills_enabled"},
			{Name: "plugins", Cut: "plugins_enabled", Items: []string{"skein@acme (off)"}, Why: "their files are their own"},
			{Name: "tool definitions", Why: "Claude's own, not published"},
		}}
	parts := Read(in)
	if len(parts) != 5 || parts[0].Bytes != 400 || !parts[0].Read || parts[1].Bytes != int64(len("standdown")+len("Stand down")) {
		t.Fatalf("parts: %+v", parts)
	}
	out := strings.Join(Lines(in.Agent, parts, in.CharsPerToken), "\n")
	for _, want := range []string{
		"acme/builder-2's start context, by part",
		"skein's brief                   100",
		"tool definitions             unread",
		"read: about 115 tokens; 2 parts unread, so the start context is more than that",
		"skills in the config home: review, deck (off)",
		"the roster could cut, in [runtime.<name>] of the agent or its kind: skills_enabled (1 of skills in the config home on)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "plugins_enabled (") || strings.Contains(out, "tool definitions                  0") {
		t.Errorf("a cut part named again, or an unread one counted as 0:\n%s", out)
	}
	none := Read(In{Agent: "acme/hub", BriefWhy: "not registered", RuntimeName: "codex", CharsPerToken: 4})
	if none[0].Read || none[0].Why != "not registered" || none[2].Read || !strings.Contains(none[2].Why, "codex") {
		t.Errorf("an unread brief and a runtime with no reader: %+v", none)
	}
}
