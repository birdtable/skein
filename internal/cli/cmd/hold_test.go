package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/phase"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein hold lists the phase file's holds, read fresh; given a scope it
// prints the entry of a new hold and where it goes, and lift the entry to
// take out, and writes nothing. An unread phase file lists nothing and
// says why, and a lift of a hold the file does not hold is refused.
//
// What it costs when this fails: a held agent asks around when the hold
// lifts, or a hold's entry makes the phase file unread for the whole fleet.
func TestHoldListsTheHoldsAndPrintsEntriesItNeverWrites(t *testing.T) { //nolint:paralleltest // serial: it swaps phaseSource, the package's own
	p := newProject(t, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"+
		"[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n[states.building]\nroles = [\"*\"]\nrepos = [\"*\"]\n"+
		"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n")
	src := &phase.Fake{Body: []byte(`{"phase":"building","decision":"AC-11","holds":[{"id":"h1a2b3c","scope":"acme/shop","owner":"hub","until":"v0.5.0 ships","reason":"the push hook changes"}]}`)}
	swap(t, &phaseSource, func(paths.Dirs, *formation.Formation) (phase.Source, error) { return src, nil })
	d := envDirs(t)

	out, code := capture(t, func() int { return Hold(d, HoldOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "h1a2b3c: pushes to acme/shop, held by hub until v0.5.0 ships: the push hook changes") || !strings.Contains(out, "1 hold, in phase.json in acme/hq") {
		t.Errorf("list: exit %d\n%s", code, out)
	}
	out, code = capture(t, func() int {
		return Hold(d, HoldOptions{File: p.file, Scope: "acme", Owner: "hub", Until: "noon", Reason: "the release drain lands"})
	})
	if code != 0 || !strings.Contains(out, "add this entry to the holds of phase.json in acme/hq") || !strings.Contains(out, `"scope":"acme","owner":"hub","until":"noon","reason":"the release drain lands"`) {
		t.Errorf("new: exit %d\n%s", code, out)
	}
	if out, code := capture(t, func() int {
		return Hold(d, HoldOptions{File: p.file, Scope: "acme/shop/x", Owner: "hub", Until: "noon", Reason: "r"})
	}); code != ending.Code(ending.Usage) || !strings.Contains(out, "is no scope") {
		t.Errorf("a bad scope: exit %d\n%s", code, out)
	}
	out, code = capture(t, func() int { return Hold(d, HoldOptions{File: p.file, Lift: "h1a2b3c"}) })
	if code != 0 || !strings.Contains(out, "take this entry out of the holds of phase.json in acme/hq") || !strings.Contains(out, `"id":"h1a2b3c"`) {
		t.Errorf("lift: exit %d\n%s", code, out)
	}
	if out, code := capture(t, func() int { return Hold(d, HoldOptions{File: p.file, Lift: "hffffff"}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "holds no hold hffffff") {
		t.Errorf("lift of no hold: exit %d\n%s", code, out)
	}
	if src.Calls == 0 {
		t.Error("the holds were not read from the phase file's source")
	}

	src.Body, src.Err = nil, errors.New("404")
	cold := d
	cold.State = isolate.TempDir(t)
	if out, code := capture(t, func() int { return Hold(cold, HoldOptions{File: p.file}) }); code != ending.Code(ending.Failed) || !strings.Contains(out, "the holds are unread") {
		t.Errorf("unread: exit %d\n%s", code, out)
	}
}
