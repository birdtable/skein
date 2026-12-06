package fake_test

import (
	"testing"

	"github.com/birdtable/skein/internal/adapters/template/fake"
	"github.com/birdtable/skein/internal/adapters/template/templatetest"
)

// The fake passes the Template slot's contract, serving one fixture.
//
// What it costs when this fails: the app's and the surfaces' tests of a
// template run on a fake that answers otherwise than an adapter will.
func TestTheFakeKeepsTheTemplateContract(t *testing.T) {
	t.Parallel()
	templatetest.Run(t, func(t *testing.T) templatetest.Case {
		t.Helper()
		return templatetest.Case{
			Template: &fake.Template{Stage: t.TempDir(), Commit: "0123abc", Fixtures: map[string]map[string]string{
				"builder@v1": {"CLAUDE.md": "# builder\n", "skills/review/SKILL.md": "review\n"},
			}},
			Name: "builder", Version: "v1", Missing: "reviewer", File: "skills/review/SKILL.md",
		}
	})
}
