//go:build cgo

package perf

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/schema"
)

// FleetDBVersion is WriteFleetDB's version: a change to what it writes
// raises it, so a database a cache kept from the old one is never read as
// the new.
const FleetDBVersion = 2

// Key names s's database in a cache: the generator's version, the record
// schema's, and every field of s, so one key is one file.
func (s FleetDB) Key() string {
	return fmt.Sprintf("fleetdb-v%d-schema%s-a%d-d%d-e%d-l%d-p%dx%d-seed%d", FleetDBVersion, schema.Version,
		s.Agents, s.Days, s.Events, s.Ledger, s.PayloadEvery, s.PayloadBytes, s.Seed)
}

// BudgetSizes are the budget run's two sizes of one fleet, the same agents
// over a short history and a long one. With scale, the epic's: three weeks
// past 200 MB against its first three days, built only where a hosted
// runner's CPU is spent on it. Without, a small fleet's week against its
// day, which a person's machine writes in seconds.
//
// Both sizes hold the same day in the round's window (Recent): with scale,
// a 42-agent fleet's 47,858 events, for each of the 40 agents its share.
// With scale, the large one's machine holds the week of job runs a busy one
// does, about 40,000, without it a tenth, and the small one's a tenth of that.
func BudgetSizes(scale bool, seed uint64) (small, large FleetDB) {
	if scale {
		large = ScaleFleetDB(seed)
		large.Recent, large.JobRuns = 47858/42, 40000
		small = large
		small.Days, small.JobRuns = 3, large.JobRuns/10
		return small, large
	}
	large = FleetDB{Agents: 40, Days: 7, Events: 30, Ledger: 5, PayloadEvery: 10, PayloadBytes: 2 << 10, Recent: 100, JobRuns: 4000, Seed: seed}
	small = large
	small.Days, small.JobRuns = 1, large.JobRuns/10
	return small, large
}

// FewAgents is s with only the few agents the roster growth is measured
// from, the same history.
func FewAgents(s FleetDB, few int) FleetDB {
	s.Agents = few
	return s
}

// CachedFleetDB is s's database under cache, at <cache>/<key>/<Project>/fleet.duckdb:
// the one there, or one written there now and moved into place whole, so a
// run that stops half way leaves no file a later run reads. It says whether
// it wrote one, and what writing it counted and took.
func CachedFleetDB(ctx context.Context, cache string, s FleetDB) (string, *DBCounts, error) {
	dir := filepath.Join(cache, s.Key())
	path := filepath.Join(dir, Project, "fleet.duckdb")
	if _, err := os.Stat(path); err == nil {
		return path, nil, nil
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", nil, err
	}
	tmp, err := os.MkdirTemp(cache, s.Key()+".writing-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(tmp) //nolint:errcheck // gone once moved; a failed write's half is left to this
	c, err := WriteFleetDB(ctx, tmp, s)
	if err != nil {
		return "", nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", nil, fmt.Errorf("perf: keep %s in the cache: %w", s.Key(), err)
	}
	return path, &c, nil
}
