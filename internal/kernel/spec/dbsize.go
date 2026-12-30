package spec

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

// A DatabaseSize is one database's size on one day: one row of the record's
// database_sizes, the day's last measure. Database is "machine" or
// "fleet-<name>", as a backup names it. Unread says why Bytes could not be
// read, and then Bytes is unread, never 0 (R5).
type DatabaseSize struct {
	Machine    string    `json:"machine"`
	Database   string    `json:"database"`
	Day        time.Time `json:"day"`
	MeasuredAt time.Time `json:"measuredAt"`
	Bytes      int64     `json:"bytes"`
	Unread     string    `json:"unread,omitempty"`
}

// SizeDay is the day at falls on, as database_sizes keys it: its start, UTC.
func SizeDay(at time.Time) time.Time { return at.UTC().Truncate(24 * time.Hour) }

// Check refuses a size the record would not keep, as ErrRefusedRow: one
// with no machine, database, day or time, a day that is not a day's start,
// or a size below 0 or beside its reason for being unread.
func (s DatabaseSize) Check() error {
	switch {
	case s.Machine == "" || s.Database == "" || s.Day.IsZero() || s.MeasuredAt.IsZero():
		return fmt.Errorf("%w: a database's size names its machine, the database, the day and when it was measured: %+v", ErrRefusedRow, s)
	case !s.Day.Equal(SizeDay(s.Day)):
		return fmt.Errorf("%w: %s is not a day's start in UTC", ErrRefusedRow, s.Day.Format(time.RFC3339))
	case s.Bytes < 0 || (s.Unread != "" && s.Bytes != 0):
		return fmt.Errorf("%w: %s measured %d bytes, unread %q", ErrRefusedRow, s.Database, s.Bytes, s.Unread)
	}
	return nil
}

// DatabaseSizes are the databases' sizes, a row a day, kept in the
// machine's database. PutDatabaseSize writes over the row of s's machine,
// database and day, so a measure taken again the same day keeps the last;
// DatabaseSizes is the machine's rows from since's day on, by database, the
// oldest day first.
type DatabaseSizes interface { //nolint:iface // a port: database/store fills it and the Engine's measure calls it, outside spec
	PutDatabaseSize(ctx context.Context, s DatabaseSize) error
	DatabaseSizeReader
}

// DatabaseSizeReader is DatabaseSizes' read alone: what doctor and the
// report hold, since only the Engine measures.
type DatabaseSizeReader interface {
	DatabaseSizes(ctx context.Context, machine string, since time.Time) ([]DatabaseSize, error)
}

// EngineDatabaseSizesPath is the socket's read of the databases' sizes.
const EngineDatabaseSizesPath = "/machine/database-sizes"

// EngineSizesAsk asks for Machine's sizes from Since's day on.
type EngineSizesAsk struct {
	Contract int       `json:"contract"`
	Machine  string    `json:"machine"`
	Since    time.Time `json:"since"`
}

// EngineSizes answers EngineSizesAsk.
type EngineSizes struct {
	Contract int            `json:"contract"`
	Sizes    []DatabaseSize `json:"sizes"`
}

// A DatabaseGrowth is one database's newest size and its growth a day.
// Bytes and At are its newest read size and when it was measured, Unread why its newest
// row was not read; PerDay is what it gained a day from its oldest read
// size to its newest, over Days days, and Days is 0 where fewer than two
// days were read, and then PerDay is unread.
type DatabaseGrowth struct {
	Database string
	Bytes    int64
	At       time.Time
	Unread   string
	PerDay   int64
	Days     int
}

// GrowthOf is each database's growth in rows, by database. A database whose
// rows were never read has Unread and no At.
func GrowthOf(rows []DatabaseSize) []DatabaseGrowth {
	by := map[string][]DatabaseSize{}
	for _, r := range rows {
		by[r.Database] = append(by[r.Database], r)
	}
	out := make([]DatabaseGrowth, 0, len(by))
	for name, rs := range by {
		slices.SortFunc(rs, func(a, b DatabaseSize) int { return a.Day.Compare(b.Day) })
		g := DatabaseGrowth{Database: name, Unread: rs[len(rs)-1].Unread}
		read := slices.DeleteFunc(slices.Clone(rs), func(r DatabaseSize) bool { return r.Unread != "" })
		if len(read) > 0 {
			first, last := read[0], read[len(read)-1]
			g.Bytes, g.At = last.Bytes, last.MeasuredAt
			if g.Days = int(last.Day.Sub(first.Day) / (24 * time.Hour)); g.Days > 0 {
				g.PerDay = (last.Bytes - first.Bytes) / int64(g.Days)
			}
		}
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b DatabaseGrowth) int { return cmp.Compare(a.Database, b.Database) })
	return out
}
