package forgeissues

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func body(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestFields holds the pattern's four fields: the fixture body's scope,
// out of scope, acceptance ids and its open questions, a checked box not
// among them; a body with none of the sections is the zero Body, not an
// error; and the pattern names its fields, an unknown one unread (R5).
func TestFields(t *testing.T) {
	t.Parallel()
	got := ReadBody(body(t, "body_full.md"))
	if !slices.Equal(got.Scope, []string{"src/**"}) {
		t.Errorf("scope = %q, want [src/**]", got.Scope)
	}
	if !slices.Equal(got.OutOfScope, []string{"src/vendor/**"}) {
		t.Errorf("out of scope = %q, want [src/vendor/**]", got.OutOfScope)
	}
	if !slices.Equal(got.Acceptance, []string{"A1", "A2"}) {
		t.Errorf("acceptance = %q, want [A1 A2]", got.Acceptance)
	}
	if got.QuestionsOpen != 2 {
		t.Errorf("questions_open = %d, want 2: a checked box is answered", got.QuestionsOpen)
	}
	if none := ReadBody(body(t, "body_none.md")); none.Scope != nil || none.OutOfScope != nil || none.Acceptance != nil || none.QuestionsOpen != 0 {
		t.Errorf("a body with no sections = %+v, want the zero Body", none)
	}
	s := &Source{Repo: "acme/skein"}
	f, err := s.Fields(Pattern)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range f {
		names = append(names, x.Name)
	}
	if !slices.Equal(names, []string{"scope", "out_of_scope", "acceptance", "questions_open"}) {
		t.Errorf("the pattern's fields = %q", names)
	}
	if _, err := s.Fields("jira"); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("an unknown pattern = %v, want ErrUnread", err)
	}
}
