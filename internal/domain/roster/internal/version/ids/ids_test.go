package ids

import (
	"maps"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster/internal/version"
)

// agent is one agent's inputs, of model m.
func agent(m string) version.Inputs {
	return version.Inputs{
		Config:       map[string]any{"kind": "builder", "permission_mode": "default"},
		Instructions: []version.Instruction{{Level: "kind", Path: "kinds/builder.md", Digest: "a1"}},
		Runtime:      version.Runtime{Name: "claude", Version: "2.1.0"},
		Model:        m,
	}
}

func roster() map[string]version.Inputs {
	return map[string]version.Inputs{"hub": agent("opus"), "builder-1": agent("sonnet"), "builder-2": agent("sonnet")}
}

// Changing one agent's model changes that agent's config_version and the
// roster_version, and no other agent's config_version; the project's rules
// and hooks move the roster_version and no agent's; a roster that adds an
// agent of a configuration it already holds is another roster; and
// template_version is the template's own, nil its empty part.
//
// What it costs when this fails: a before-and-after comparison joins two
// fleets that differ, or splits one that did not change.
func TestIDs(t *testing.T) {
	t.Parallel()
	before := roster()
	after := roster()
	after["builder-2"] = agent("opus")
	for name := range before {
		b, a := ConfigVersion(before[name]), ConfigVersion(after[name])
		if moved := b != a; moved != (name == "builder-2") {
			t.Errorf("%s's config_version %s -> %s: moved %t", name, b, a, moved)
		}
		if len(b) != version.IDLen {
			t.Errorf("%s's config_version %q is not %d hex", name, b, version.IDLen)
		}
	}
	r := RosterVersion(before, Project{})
	if RosterVersion(after, Project{}) == r {
		t.Error("one agent's model changed and the roster_version did not")
	}
	if len(r) != version.IDLen {
		t.Errorf("roster_version %q is not %d hex", r, version.IDLen)
	}
	if again := RosterVersion(maps.Clone(before), Project{Rules: []version.Rule{}, Hooks: nil}); again != r {
		t.Errorf("the same roster: %s, then %s", r, again)
	}
	ruled := Project{Rules: []version.Rule{{Key: "rules.redact", Level: "project", ValueDigest: "d1"}}}
	if RosterVersion(before, ruled) == r {
		t.Error("a project rule did not move the roster_version")
	}
	hooked := Project{Hooks: []version.Hook{{Name: "lint", Digest: "h1", Mode: "closed"}}}
	if h := RosterVersion(before, hooked); h == r || h == RosterVersion(before, ruled) {
		t.Error("a project hook did not move the roster_version, or reads as a rule")
	}
	grown := roster()
	grown["builder-3"] = agent("sonnet")
	if RosterVersion(grown, Project{}) == r {
		t.Error("a roster that adds a builder reads as the one without it")
	}
	renamed := map[string]version.Inputs{"hub": agent("opus"), "builder-1": agent("sonnet"), "builder-9": agent("sonnet")}
	if RosterVersion(renamed, Project{}) == r {
		t.Error("a roster with an agent renamed reads as the one before")
	}

	none := TemplateVersion(nil)
	t1 := TemplateVersion(&version.Template{Name: "team-with-review", Version: "1.4.0", Digest: "t1"})
	t2 := TemplateVersion(&version.Template{Name: "team-with-review", Version: "1.4.0", Digest: "t2"})
	if len(none) != version.IDLen || none == t1 || t1 == t2 {
		t.Errorf("template_version: none %s, t1 %s, t2 %s", none, t1, t2)
	}
	if again := TemplateVersion(&version.Template{Name: "team-with-review", Version: "1.4.0", Digest: "t1"}); again != t1 {
		t.Errorf("one template: %s, then %s", t1, again)
	}
}
