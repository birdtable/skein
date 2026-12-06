package instr

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster/internal/version"
)

// inputs is an agent's version inputs with the project's instruction file
// at path, holding body.
func inputs(path string, body []byte) version.Inputs {
	return version.Inputs{
		Config: map[string]any{"kind": "builder"},
		Instructions: []version.Instruction{
			Instruction("machine", "machine.md", []byte("# box\n")),
			Instruction("project", path, body),
		},
		Runtime: version.Runtime{Name: "claude", Version: "2.1.0"},
	}
}

// Moving an instruction file keeps its part and the configuration's id;
// changing one byte changes both; an unread file is never the part of one
// read empty; and the part is the one version.Parts makes, its role as name
// and level, with no path in it.
//
// What it costs when this fails: a roster moved to another folder or
// machine records a new config_version and every start looks like a change,
// or an edited role card keeps its old id and nothing says it moved.
func TestInstructionParts(t *testing.T) {
	t.Parallel()
	body := []byte("# acme\n\nBuild one ticket at a time.\n")
	here, moved := inputs("skein.md", body), inputs("docs/agents/skein.md", body)
	if version.ID(here) != version.ID(moved) {
		t.Errorf("a moved file changed the id: %s -> %s", version.ID(here), version.ID(moved))
	}
	if Part(here.Instructions[1]) != Part(moved.Instructions[1]) {
		t.Errorf("a moved file's part: %+v, then %+v", Part(here.Instructions[1]), Part(moved.Instructions[1]))
	}
	edited := slices.Clone(body)
	edited[len(edited)-2] = '!'
	changed := inputs("skein.md", edited)
	if version.ID(changed) == version.ID(here) || Part(changed.Instructions[1]) == Part(here.Instructions[1]) {
		t.Error("a changed byte kept the id and the part")
	}
	if Part(Unread("project", "skein.md")) == Part(Instruction("project", "skein.md", nil)) {
		t.Error("an unread file is the part of an empty one")
	}
	want := Part(here.Instructions[1])
	if want.Name != "project" || want.Level != "project" || want.Digest != Digest(body) {
		t.Errorf("the part %+v, want role project and the body's digest", want)
	}
	if !slices.Contains(version.Parts(here), want) {
		t.Errorf("version.Parts holds no %+v", want)
	}
}
