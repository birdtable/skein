package phase

import (
	"strings"
	"testing"
)

// A phase file's holds are read whole, and a hold short of its id, scope,
// owner, condition or reason, an id named twice, or a branch that is no
// pattern makes the file unread, which holds every push: a hold the gate
// can't read never lets a push through.
//
// What it costs when this fails: a hold with a typo lifts every hold in
// silence, or a hold with no reason refuses pushes with nothing to read.
func TestAPhaseFileReadsItsHoldsAndABadHoldIsUnread(t *testing.T) {
	t.Parallel()
	const head = `{"phase":"building","decision":"AC-11","holds":[`
	ok := head + `{"id":"h1a2b3c","scope":"acme/shop","branch":"release/*","owner":"hub","until":"0.5.0 ships","reason":"the hook changes","since":"2026-12-12T19:40Z"}]}`
	f, err := Parse([]byte(ok))
	if err != nil || len(f.Holds) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	h := f.Holds[0]
	if got := h.Line(); got != "h1a2b3c: pushes to acme/shop on branches release/*, held by hub until 0.5.0 ships (since 2026-12-12T19:40Z): the hook changes" {
		t.Errorf("line %q", got)
	}
	if again, err := Parse([]byte(head + h.Entry() + `]}`)); err != nil || again.Holds[0] != h {
		t.Errorf("the entry does not read back: %+v %v", again, err)
	}
	for name, c := range map[string]struct{ holds, says string }{
		"no reason":   {`{"id":"h1","scope":"acme","owner":"hub","until":"noon"}`, "hold 1: the hold has no reason"},
		"blank owner": {`{"id":"h1","scope":"acme","owner":" ","until":"noon","reason":"r"}`, "has no owner"},
		"no id":       {`{"scope":"acme","owner":"hub","until":"noon","reason":"r"}`, "has no id"},
		"twice":       {`{"id":"h1","scope":"acme","owner":"hub","until":"noon","reason":"r"},{"id":"h1","scope":"acme/shop","owner":"hub","until":"noon","reason":"r"}`, "names hold h1 twice"},
		"bad branch":  {`{"id":"h1","scope":"acme","branch":"release/[","owner":"hub","until":"noon","reason":"r"}`, "which is no pattern"},
	} {
		if _, err := Parse([]byte(head + c.holds + `]}`)); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}
