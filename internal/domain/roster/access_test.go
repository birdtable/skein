package roster

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// #2414, G-609: each of the six accesses a launcher needs
// gives one finding, words' own line with a fix after it, and the line a
// blocked start is refused with is that finding's text. A usable access, and
// a check that is not one of the six, give none.
//
// What it costs when this fails: doctor says one thing and the refused start
// another, or a missing access is named with no way to mend it.
func TestAccessFindings(t *testing.T) {
	t.Parallel()
	if len(Accesses()) != 6 {
		t.Fatalf("%d accesses, want reach, caller, may run, accounts, repo and trust", len(Accesses()))
	}
	for _, check := range Accesses() {
		for _, got := range []spec.Tri{spec.No, spec.Unread} {
			a := access.Access{Of: "acme", Got: got, Detail: "said no", Where: "machine.toml [launcher]"}
			f, ok := FindingOf(check, a)
			if !ok {
				t.Fatalf("%s %v: no finding", check, got)
			}
			a.Check = check
			want, _ := words.Of(a)
			if f.Line() != want.Line() {
				t.Errorf("%s: %q, not words' one text %q", check, f.Line(), want.Line())
			}
			if f.Fix == "" || !strings.HasSuffix(f.Text(), "; fix: "+f.Fix) || !strings.HasPrefix(f.Text(), want.Line()) {
				t.Errorf("%s: %q holds no fix after the finding", check, f.Text())
			}
			if r := Refusal(f); r != f.Text() {
				t.Errorf("%s: the refusal %q is not the finding %q", check, r, f.Text())
			}
		}
		if _, ok := FindingOf(check, access.Access{Of: "acme", Got: spec.Yes}); ok {
			t.Errorf("%s: a usable access gave a finding", check)
		}
	}
	if _, ok := FindingOf("weather", access.Access{Of: "acme", Got: spec.No}); ok {
		t.Error("a check that is not one of the six gave a finding")
	}
}
