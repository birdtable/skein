package index

import (
	"testing"
)

// The read pool's connections are opened, and have
// read the schema, when the pool is made, outside every read's deadline,
// and so are they again after upkeep has changed the schema: before any
// read, the pool holds Pool idle connections and has opened no more, and
// after a round's upkeep it still does. Counted, never timed.
//
// What it costs when this fails: under load the first read of a fresh
// index, or the first after upkeep, spends its 2 s on opening a
// connection and parsing the schema, and says the index is behind or
// unread (status, the view and doctor).
func TestTheReadPoolIsOpenBeforeAnyReadAndAgainAfterUpkeep(t *testing.T) {
	t.Parallel()
	for _, pool := range []int{1, 2} {
		o := opts()
		o.Pool = pool
		x, err := Open(ctx, t.TempDir(), o)
		if err != nil {
			t.Fatal(err)
		}
		if err := x.ensure(ctx, false); err != nil {
			t.Fatal(err)
		}
		if x.warmed != pool {
			t.Errorf("pool %d: %d connections warmed when the pool was made", pool, x.warmed)
		}
		st := x.r.Stats()
		if st.Idle != pool || st.OpenConnections != pool+1 || st.InUse != 1 {
			t.Errorf("pool %d before any read: %d open, %d idle, %d in use; want %d idle beside Version's one", pool, st.OpenConnections, st.Idle, st.InUse, pool)
		}
		warmedAt := x.r.Stats().WaitCount
		if _, err := x.Round(ctx, Budget{}, func(Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if x.upkept.IsZero() {
			t.Fatalf("pool %d: the round ran no upkeep", pool)
		}
		if x.warmed != 2*pool {
			t.Errorf("pool %d: %d connections warmed after upkeep changed the schema, want %d", pool, x.warmed, 2*pool)
		}
		if st := x.r.Stats(); st.Idle != pool || st.OpenConnections != pool+1 || st.WaitCount != warmedAt {
			t.Errorf("pool %d after upkeep: %d open, %d idle, %d waits (%d before); want the %d warmed again, no more", pool, st.OpenConnections, st.Idle, st.WaitCount, warmedAt, pool)
		}
		x.Close()
	}
}
