package startctx

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// runtimeParts is a runtime whose config-home skills are cut where the
// settings name an allow-list: on are the skills a start loads with none.
type runtimeParts struct{ on []string }

func (r runtimeParts) StartContext(s spec.SettingsSpec) []spec.ContextPart {
	skills := spec.ContextPart{Name: "skills in the config home", Read: true, Cut: "skills_enabled"}
	for _, name := range r.on {
		if s.SkillsEnabled != nil && !strings.Contains(strings.Join(s.SkillsEnabled, ","), name) {
			skills.Items = append(skills.Items, name+" (off)")
			continue
		}
		skills.Bytes += 20
		skills.Items = append(skills.Items, name)
	}
	return []spec.ContextPart{skills,
		{Name: "plugins", Cut: "plugins_enabled", Items: []string{"skein@acme (off)"}, Why: "their files are their own"},
		{Name: "tool definitions", Why: "Claude's own, not published"},
	}
}

// briefIn is a brief whose kind instructions run past a small cap.
func briefIn() *brief.Input {
	return &brief.Input{Agent: "builder-2", Kind: "builder", Chain: []string{"hub"}, Lead: "hub",
		Instructions: []brief.Instruction{{Level: "kind", Path: "kinds/builder.md", File: "/acme/kinds/builder.md", Text: strings.Repeat("Build the shop. ", 400)}}}
}

// A start context is read part by part, twice: before the roster's cuts (no
// allow-lists, the brief at spec.BriefMax) and after them, as the agent
// starts. skein's brief and skills count by what they add and the runtime's
// parts as it says them, each in tokens over chars_per_token. A part that
// can't be read prints unread on both sides, never 0, and the total says the
// start context is more than it counts. [brief] max_chars shortens the brief,
// naming what it cut, and skills_enabled cuts the home's skills; a key whose
// part is already cut to nothing is not named again (#2649, #136).
//
// What it costs when this fails: an unread part reads as nothing, so the
// start context looks smaller than it is; the cuts' effect cannot be read;
// or the roster is told to cut what it already cut.
func TestAStartContextReadsByPartBeforeAndAfterTheCuts(t *testing.T) {
	t.Parallel()
	in := In{Agent: "acme/builder-2", Brief: briefIn(), BriefMax: 2_000, CharsPerToken: 4,
		Skills:   map[string]string{"standdown": "---\nname: standdown\ndescription: Stand down\n---\nbody that is not listed\n"},
		Runtime:  runtimeParts{on: []string{"review", "deck"}},
		Settings: spec.SettingsSpec{SkillsEnabled: []string{"review"}}}
	r := Read(in)
	if len(r.Before) != 5 || len(r.After) != 5 {
		t.Fatalf("reading: %+v", r)
	}
	b, a := r.Before[0], r.After[0]
	if !a.Read || a.Bytes > 2_000 || b.Bytes <= a.Bytes || b.Bytes > spec.BriefMax || a.Cut != CutBrief {
		t.Errorf("the brief: before %d bytes, after %d: want after within 2000 and below before, before within %d", b.Bytes, a.Bytes, spec.BriefMax)
	}
	if r.Before[2].Bytes != 40 || r.After[2].Bytes != 20 {
		t.Errorf("the home's skills: before %d bytes, after %d: want 40 and 20", r.Before[2].Bytes, r.After[2].Bytes)
	}
	if r.After[1].Bytes != int64(len("standdown")+len("Stand down")) {
		t.Errorf("skein's skills: %d bytes", r.After[1].Bytes)
	}
	out := strings.Join(Lines(in.Agent, r, in.CharsPerToken), "\n")
	for _, want := range []string{
		"acme/builder-2's start context, by part",
		"part                         before    after  cut by",
		"skills in the config home        10        5  skills_enabled",
		"tokens before the roster's cuts, ",
		"the roster could cut, in [runtime.<name>] of the agent or its kind: skills_enabled (1 of skills in the config home on)",
		"tool definitions             unread   unread                    Claude's own, not published",
		"; 2 parts unread, so the start context is more than that",
		"skein's brief: kind instructions: kinds/builder.md (",
		"skills in the config home: review, deck (off)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "plugins_enabled (") || strings.Contains(out, "max_chars (") || strings.Contains(out, "tool definitions                  0") {
		t.Errorf("a cut part named again, or an unread one counted as 0:\n%s", out)
	}
	none := Read(In{Agent: "acme/hub", BriefWhy: "not registered", RuntimeName: "codex", CharsPerToken: 4})
	if none.After[0].Read || none.Before[0].Read || none.After[0].Why != "not registered" || none.After[2].Read || !strings.Contains(none.After[2].Why, "codex") {
		t.Errorf("an unread brief and a runtime with no reader: %+v", none)
	}
}
