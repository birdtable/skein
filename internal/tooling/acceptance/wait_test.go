package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// A wait on a tag is only said by a dry run and recorded by --apply, for an
// agent of the roster and for the time --for gives; a person, who has no
// inbox to tell, is refused (#3591).
//
// What it costs when this fails: an agent is told of a run it never asked
// for, or a wait is recorded by a dry run, or one a person made waits for
// a note nobody reads.
func TestAWaitIsRecordedOnlyOnApply(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	if r := run("wait", "acme/shop", "v0.3.0"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Stderr, "only an agent") {
		t.Errorf("a person's wait: exit %d:\n%s", r.Code, r.Out())
	}
	env["SKEIN_AGENT"] = "builder"
	before := stateWithoutIndex(t, env)
	r := run("wait", "acme/shop", "v0.3.0", "--for", "2h")
	if r.Code != 0 || !strings.Contains(r.Out(), "would tell builder once when the first run on v0.3.0") {
		t.Fatalf("a dry wait: exit %d:\n%s", r.Code, r.Out())
	}
	for p, sum := range stateWithoutIndex(t, env) {
		if before[p] != sum {
			t.Errorf("a dry wait wrote %s", p)
		}
	}
	r = run("wait", "acme/shop", "v0.3.0", "--for", "2h", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "will tell builder once when the first run on v0.3.0") {
		t.Errorf("an applied wait: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("wait", "acme", "v0.3.0", "--apply"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("a repo with no owner: exit %d:\n%s", r.Code, r.Out())
	}
}
