package spec

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// A DatabaseLayout is the record version a release leaves its databases at.
// An older release refuses a database at a later one.
type DatabaseLayout struct{ Machine, Fleet int }

// databaseLayouts are the releases a person can go back to, each by the last
// step it shipped, so a row never changes. Every step after a row's only adds
// (database/store holds it to that), so its release reads and writes the
// tables as they are, and only the version stands in its way.
var databaseLayouts = map[string]DatabaseLayout{ //nolint:gochecknoglobals // what shipped, read only
	"v0.7.0": {Machine: 4, Fleet: 3},
	"v0.7.1": {Machine: 4, Fleet: 3},
	"v0.8.0": {Machine: 7, Fleet: 5},
	"v0.8.1": {Machine: 7, Fleet: 5},
	"v0.8.2": {Machine: 7, Fleet: 5},
}

// DatabaseReleases are the releases DatabaseLayoutOf knows, in order.
func DatabaseReleases() []string {
	out := make([]string, 0, len(databaseLayouts))
	for r := range databaseLayouts {
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

// DatabaseLayoutOf is the layout release leaves its databases at, and for one
// it does not know an error naming those it does.
func DatabaseLayoutOf(release string) (DatabaseLayout, error) {
	l, ok := databaseLayouts[release]
	if !ok {
		return DatabaseLayout{}, fmt.Errorf("the databases can't be set back to %q: this release knows the way back to %s", release, strings.Join(DatabaseReleases(), ", "))
	}
	return l, nil
}

// Of is l's version of the database name, "machine" or "fleet-<name>".
func (l DatabaseLayout) Of(name string) int {
	if name == MachineDatabaseName {
		return l.Machine
	}
	return l.Fleet
}

// A StepsBack is a database whose record version can be set back, every table
// and row kept, so an older release opens it.
type StepsBack interface { //nolint:iface // a port: database/store fills it and database/upkeep calls it, outside spec
	StepBack(ctx context.Context, version int) error
}
