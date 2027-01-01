//go:build cgo

package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// offline is the database's configuration, in this order: the folders it
// may read and write (the database's own, where it is a file), access to
// any other file or the network off, extensions neither installed nor
// loaded (built in or not, by INSTALL, LOAD or on first use, community or
// core), / between two integers an integer as SQLite and PostgreSQL read
// it, which the record's views are written in, its share of the machine
// (share: its threads, and its memory bound), freed memory given back to the
// system by DuckDB's allocator as its decay times say, and not only as the
// next statement allocates, which on a quiet database keeps tens of megabytes
// (Linux alone: DuckDB's own allocator is in no other build, and the setting
// does nothing there), and lock_configuration last,
// which refuses every SET after, so no statement turns any of them back on. JSON and Parquet are built into the
// driver's library, so they read and write inside the folders as before.
func offline(folders []string, share spec.DatabaseShare) []string {
	quoted := make([]string, len(folders))
	for i, f := range folders {
		quoted[i] = "'" + strings.ReplaceAll(f, "'", "''") + "'"
	}
	return []string{
		"SET allowed_directories = [" + strings.Join(quoted, ", ") + "]",
		"SET enable_external_access = false",
		"SET autoinstall_known_extensions = false",
		"SET autoload_known_extensions = false",
		"SET allow_community_extensions = false",
		"SET GLOBAL integer_division = true",
		"SET threads = " + strconv.Itoa(share.Threads),
		"SET memory_limit = '" + memoryLimit(share.Memory) + "'",
		"SET allocator_background_threads = true",
		"SET lock_configuration = true",
	}
}

// memoryLimit is bytes as DuckDB's memory_limit takes it, in whole KiB,
// rounded up.
func memoryLimit(bytes int64) string {
	return strconv.FormatInt((bytes+1023)>>10, 10) + "KiB"
}

// schema is the store's tables. facts is the record's, as schema/record
// declares it, and so are ledger and content, which keeps each ledger
// line's payload (ledger.go), and tombstones, one row an erasure
// (tombstone.go); claims and cursors are the store's own,
// since the record's claims has another shape and the record keeps no
// cursors of this kind.
// seq keeps the order the store was given rows in, which Query answers in
// and pages by: the record leaves its value to the store, which gives each
// row the next of one sequence, facts' and claims' alike.
func schema() ([]string, error) {
	var tables []string
	for _, name := range []string{"facts", "content", "ledger", "tombstones", "anchors"} {
		t, err := recordTable(name)
		if err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	return []string{
		"CREATE SEQUENCE IF NOT EXISTS seq",
		tables[0],
		tables[1],
		tables[2],
		tables[3],
		tables[4],
		"ALTER TABLE facts ALTER COLUMN seq SET DEFAULT nextval('seq')",
		`CREATE TABLE IF NOT EXISTS claims (
		seq BIGINT NOT NULL DEFAULT nextval('seq'),
		entity VARCHAR NOT NULL, field VARCHAR NOT NULL, value VARCHAR NOT NULL,
		source VARCHAR NOT NULL, confidence INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS cursors (
		source VARCHAR PRIMARY KEY, cursor VARCHAR NOT NULL)`,
	}, nil
}

// A view is a named read Query answers: a table, and the columns of its
// rows in order. A filter's keys are these columns.
type view struct {
	table   string
	columns []string
}

// viewOf is the view Query answers to name, and whether there is one.
func viewOf(name string) (view, bool) {
	switch name {
	case spec.ViewFacts:
		return view{"facts", []string{"entity", "field", "value", "source"}}, true
	case spec.ViewClaims:
		return view{"claims", []string{"entity", "field", "value", "source", "confidence"}}, true
	}
	return view{}, false
}

// Store is a spec.Store on one DuckDB database.
type Store struct {
	db  *sql.DB
	hot *preparing // the connector, which keeps the hot statements prepared (hot.go)
}

var _ spec.Store = (*Store)(nil)

// Open opens the database at path, making it and its tables where they are
// missing; "" is a database in memory, gone at Close.
func Open(ctx context.Context, path string) (*Store, error) {
	db, hot, err := connectHot(ctx, path, spec.FleetShare())
	if err != nil {
		return nil, err
	}
	stmts, err := schema()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("make the store's tables: %w", err), db.Close())
	}
	for _, q := range stmts {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return nil, errors.Join(fmt.Errorf("make the store's tables: %w", err), db.Close())
		}
	}
	return &Store{db: db, hot: hot}, nil
}

// OpenAsItIs opens the database at path to be read, with no step to this
// skein's version and nothing written: for one that does not open, one a
// newer skein wrote or one whose step fails.
func OpenAsItIs(ctx context.Context, path string) (*Store, error) {
	db, hot, err := connectHot(ctx, path, spec.FleetShare(), "&access_mode=read_only")
	if err != nil {
		return nil, fmt.Errorf("read the database at %s as it is: %w", path, err)
	}
	return &Store{db: db, hot: hot}, nil
}

// Close closes the database, once no read holds it (closeOnce), or says its
// close has not returned (closeBounded).
func (s *Store) Close() error { return closeBounded(s.hot.path, s.hot.within(), s.db) }

// closeOnce closes db and returns once no read holds it, or says one still
// does after closeWait. The driver opens a path through DuckDB's cache of
// open databases, and a read in flight keeps the closed one open: the next
// open of its path, a restore's, would get the database that was there
// before, not the file now in its place.
func closeOnce(db *sql.DB) error {
	err := db.Close()
	for by := time.Now().Add(closeWait); db.Stats().OpenConnections > 0; {
		if time.Now().After(by) {
			return errors.Join(err, fmt.Errorf("a read still holds the database %s after its close", closeWait))
		}
		time.Sleep(closePoll)
	}
	return err
}

// How long Close waits for the reads in flight, and how often it looks.
const (
	closeWait = 30 * time.Second
	closePoll = 5 * time.Millisecond
)

// connect opens the database at path under offline, with a fleet's share,
// "" one in memory, which may read and write no file. The configuration is the database's, not
// a connection's: the first connection sets it and locks it, and each one
// after finds it locked and leaves it as it is.
func connect(ctx context.Context, path string) (*sql.DB, error) {
	db, _, err := connectHot(ctx, path, spec.FleetShare())
	return db, err
}

// connectHot is connect, on share, and the connector its
// connections come from, which keeps the hot statements prepared (hot.go).
func connectHot(ctx context.Context, path string, share spec.DatabaseShare, options ...string) (*sql.DB, *preparing, error) {
	// The driver reads what follows a ? in the path as configuration. The
	// store adds its own there, asOpened, and a caller's path brings none.
	if strings.ContainsAny(path, "?#") {
		return nil, nil, fmt.Errorf("open the database at %q: its path holds no ? or #", path)
	}
	if err := checkClosed(path); err != nil {
		return nil, nil, err
	}
	var folders []string
	if path != "" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, nil, fmt.Errorf("open the database at %q: %w", path, err)
		}
		// DuckDB checks the folders before it resolves a relative path, so
		// they are absolute.
		path, folders = abs, []string{filepath.Dir(abs)}
	}
	set := offline(folders, share)
	// Each connection the pool opens later runs this too, after the caller
	// may be gone: its context is the caller's, never cancelled.
	ctx = context.WithoutCancel(ctx)
	remake := func() (driver.Connector, error) { return newConnector(ctx, path, set, options...) }
	c, err := remake()
	if err != nil {
		return nil, nil, fmt.Errorf("open the database at %q: %w", path, err)
	}
	hot := &preparing{path: path, inner: c, remake: remake, open: map[uint64]int{}, bound: share.Memory}
	return sql.OpenDB(hot), hot, nil
}

// asOpened is what a database is opened with, after its path as the driver
// reads it: no async thread. DuckDB starts four a core as a database opens,
// 48 on 12 cores, for reads that wait on a network, and joins them at its
// close; each fleet's database had its own. The thread a statement runs on
// does their reads itself. It is no SET of offline's: the first one runs
// once they have started.
const asOpened = "?async_threads=0"

// newConnector is path's connector, each connection set up by set. The
// configuration is the database's: the first connection of each connector
// sets it, and one opening beside it waits, so none sets it half way past
// another's lock.
func newConnector(ctx context.Context, path string, set []string, options ...string) (driver.Connector, error) {
	var mu sync.Mutex
	configured := false
	c, err := duckdb.NewConnector(path+asOpened+strings.Join(options, ""), func(c driver.ExecerContext) error {
		mu.Lock()
		defer mu.Unlock()
		if configured {
			return nil
		}
		configured = true
		for i, q := range set {
			if _, err := c.ExecContext(ctx, q, nil); err != nil {
				// Only the first connection's configuration ends in the lock,
				// so a lock found at the first SET is that one's, whole.
				if i == 0 && strings.Contains(err.Error(), "the configuration has been locked") {
					return nil
				}
				return fmt.Errorf("configure the database (%s): %w", q, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err // a nil connector, never a nil *Connector in one
	}
	return c, nil
}

// Put writes facts and source's cursor in one transaction: a fact with no
// entity or field refuses the whole round, and a fact already held by its
// natural key (entity, field, source, at) is skipped.
func (s *Store) Put(ctx context.Context, facts []spec.Fact, source, cursor string) error {
	return s.commit(ctx, []write{putWrite(facts, source, cursor)})[0]
}

// Claim adds one claim row; a claim never updates another.
func (s *Store) Claim(ctx context.Context, entity, field, value, source string, confidence spec.Confidence) error {
	return s.commit(ctx, []write{claimWrite(entity, field, value, source, confidence)})[0]
}

// Head is the last link of machine's chain in this database, the zero Head
// where it has none.
func (s *Store) Head(ctx context.Context, machine string) (spec.Head, error) {
	return headOf(ctx, s.db, machine)
}

// Query reads view's rows whose columns equal filter's values, in the order
// the store was given them: page.Limit of them after page.Cursor, every one
// left when Limit is 0. A view or a filter column it does not know is an
// error.
func (s *Store) Query(ctx context.Context, name string, filter map[string]string, page spec.Page) (out spec.Rows, err error) {
	v, ok := viewOf(name)
	if !ok {
		return spec.Rows{}, fmt.Errorf("no view %q: the two are %q and %q", name, spec.ViewFacts, spec.ViewClaims)
	}
	after := int64(0)
	if page.Cursor != "" {
		n, perr := strconv.ParseInt(page.Cursor, 10, 64)
		if perr != nil {
			return spec.Rows{}, fmt.Errorf("cursor %q is not one this store gave", page.Cursor)
		}
		after = n
	}
	where, args := []string{"seq > ?"}, []any{after}
	for _, k := range slices.Sorted(maps.Keys(filter)) {
		if !slices.Contains(v.columns, k) {
			return spec.Rows{}, fmt.Errorf("view %q has no column %q to filter on", name, k)
		}
		where = append(where, k+" = ?")
		args = append(args, filter[k])
	}
	q := fmt.Sprintf("SELECT seq, %s FROM %s WHERE %s", //nolint:gosec // names from viewOf, values bound
		strings.Join(v.columns, ", "), v.table, strings.Join(where, " AND "))
	if page.Limit > 0 {
		q += " QUALIFY row_number() OVER (ORDER BY seq) <= " + strconv.Itoa(page.Limit+1) // one past the page says whether another follows
	}
	q += " ORDER BY seq"
	rs, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return spec.Rows{}, fmt.Errorf("query %q: %w", name, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	var last int64
	for rs.Next() {
		if page.Limit > 0 && len(out.Rows) == page.Limit {
			out.Next = strconv.FormatInt(last, 10)
			break
		}
		row := make([]string, len(v.columns))
		dest := []any{&last}
		for i := range row {
			dest = append(dest, &row[i])
		}
		if serr := rs.Scan(dest...); serr != nil {
			return spec.Rows{}, fmt.Errorf("read a row of %q: %w", name, serr)
		}
		out.Rows = append(out.Rows, row)
	}
	return out, rs.Err()
}

// Append takes line, a sealed ledger line, as the next link of its
// machine's chain in this database (ledger.go), and says where it went.
func (s *Store) Append(ctx context.Context, line []byte) (spec.Head, error) {
	var h spec.Head
	err := s.commit(ctx, []write{appendWrite(line, &h)})[0]
	return h, err
}

// Subscribe is not built yet.
func (s *Store) Subscribe(context.Context, map[string]string, string) (<-chan spec.Fact, error) {
	return nil, spec.ErrNotYet
}

// Replicate is not built yet.
func (s *Store) Replicate(context.Context, string, string) (string, error) { return "", spec.ErrNotYet }

// Tombstone erases the piece of content line names (tombstone.go) and says
// where in its chain the line went.
func (s *Store) Tombstone(ctx context.Context, line []byte) (spec.Head, error) {
	var h spec.Head
	err := s.commit(ctx, []write{tombstoneWrite(line, &h)})[0]
	return h, err
}
