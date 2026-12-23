package rostertree

import (
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
)

// [record] is part of each agent's configuration, so a change of it is a
// change of the config's hash, and a project without it keeps the hash it
// had.
func TestTheRecordKeysAreInTheConfiguration(t *testing.T) {
	t.Parallel()
	e := domainroster.Effective{Schema: domainroster.EffectiveSchema, Project: "acme"}
	unset := e.Digested()
	e.Record = &formation.Record{Anchor: &formation.Anchoring{To: "https://tsa.example.com", Every: "1h"}}
	set := e.Digested()
	e.Record.Anchor.Every = "24h"
	if set == unset || e.Digested() == set {
		t.Errorf("the hash with no [record] %s, anchored hourly %s, daily %s: want three", unset, set, e.Digested())
	}
}
