package config

import (
	"testing"

	"github.com/birdtable/skein/internal/formation"
)

// [record] is part of each agent's configuration, so a change of it is a
// change of the config's hash, and a project without it keeps the hash it
// had.
func TestTheRecordKeysAreInTheConfiguration(t *testing.T) {
	t.Parallel()
	e := Effective{Schema: Schema, Project: "acme"}
	unset := e.digest()
	e.Record = &formation.Record{Retention: map[string]formation.Retention{"full": {For: "400d", Then: "nothing"}}}
	set := e.digest()
	e.Record.Retention["full"] = formation.Retention{For: "7y", Then: "nothing"}
	if set == unset || e.digest() == set {
		t.Errorf("the hash with no [record] %s, with 400d %s, with 7y %s: want three", unset, set, e.digest())
	}
}
