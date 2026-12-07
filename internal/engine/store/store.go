//go:build cgo

// Package store is the Store port (spec.Store) on DuckDB, embedded: the
// record kept in one database file, or in memory. DuckDB is a C library, so
// with cgo off the package has no files and an importer's build says so.
//
// DuckDB fetches and loads an extension on first use unless told not to.
// Open turns both off and locks the configuration, so nothing is downloaded
// when skein runs; JSON and Parquet are built into the driver's libraries
// and work with both off (the package's test holds it).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// offline is the database's configuration as it opens, before any
// connection: extensions are neither downloaded nor loaded on first use,
// and lock_configuration refuses every SET after, so no statement turns
// them back on.
const offline = "?autoinstall_known_extensions=false&autoload_known_extensions=false&lock_configuration=true"

// schema is the record's tables. seq keeps the order the store was given
// rows in, which Query answers in and pages by.
func schema() []string {
	return []string{
		"CREATE SEQUENCE IF NOT EXISTS seq",
		`CREATE TABLE IF NOT EXISTS facts (
		seq BIGINT NOT NULL DEFAULT nextval('seq'),
		entity VARCHAR NOT NULL, field VARCHAR NOT NULL, value VARCHAR NOT NULL,
		source VARCHAR NOT NULL, read_at TIMESTAMP NOT NULL,
		PRIMARY KEY (entity, field, source, read_at))`,
		`CREATE TABLE IF NOT EXISTS claims (
		seq BIGINT NOT NULL DEFAULT nextval('seq'),
		entity VARCHAR NOT NULL, field VARCHAR NOT NULL, value VARCHAR NOT NULL,
		source VARCHAR NOT NULL, confidence INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS cursors (
		source VARCHAR PRIMARY KEY, cursor VARCHAR NOT NULL)`,
	}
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
	db *sql.DB
}

var _ spec.Store = (*Store)(nil)

// Open opens the database at path, making it and its tables where they are
// missing; "" is a database in memory, gone at Close.
func Open(ctx context.Context, path string) (*Store, error) {
	// The driver reads its configuration from after a ? in the path, as a
	// URL's query.
	if strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("open the store at %q: a store's path holds no ? or #", path)
	}
	c, err := duckdb.NewConnector(path+offline, nil)
	if err != nil {
		return nil, fmt.Errorf("open the store at %q: %w", path, err)
	}
	db := sql.OpenDB(c)
	for _, q := range schema() {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return nil, errors.Join(fmt.Errorf("make the store's tables: %w", err), db.Close())
		}
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Put writes facts and source's cursor in one transaction: a fact with no
// entity or field refuses the whole round, and a fact already held by its
// natural key (entity, field, source, at) is skipped.
func (s *Store) Put(ctx context.Context, facts []spec.Fact, source, cursor string) (err error) {
	for i, f := range facts {
		if f.Entity == "" || f.Field == "" {
			return fmt.Errorf("fact %d of %d has no entity or no field: the round is refused", i+1, len(facts))
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := tx.Rollback(); !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	for _, f := range facts {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO facts (entity, field, value, source, read_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			f.Entity, f.Field, f.Value, f.Source, f.At.UTC()); err != nil {
			return fmt.Errorf("put a fact of %s: %w", f.Entity, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cursors (source, cursor) VALUES (?, ?) ON CONFLICT (source) DO UPDATE SET cursor = excluded.cursor`,
		source, cursor); err != nil {
		return fmt.Errorf("put the cursor of %s: %w", source, err)
	}
	return tx.Commit()
}

// Claim adds one claim row; a claim never updates another.
func (s *Store) Claim(ctx context.Context, entity, field, value, source string, confidence spec.Confidence) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO claims (entity, field, value, source, confidence) VALUES (?, ?, ?, ?, ?)`,
		entity, field, value, source, int(confidence))
	return err
}

// Head is the zero Head for every machine: no chain is kept here until
// Append is (spec.Store says who owns it).
func (s *Store) Head(context.Context, string) (spec.Head, error) { return spec.Head{}, nil }

// Query reads view's rows whose columns equal filter's values, in the order
// the store was given them: page.Limit of them after page.Cursor, every one
// left when Limit is 0. A view or a filter column it does not know is an
// error.
func (s *Store) Query(ctx context.Context, name string, filter map[string]string, page spec.Page) (out spec.Rows, err error) {
	v, ok := viewOf(name)
	if !ok {
		return spec.Rows{}, fmt.Errorf("no view %q: the views are %q and %q", name, spec.ViewFacts, spec.ViewClaims)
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
	q := fmt.Sprintf("SELECT seq, %s FROM %s WHERE %s ORDER BY seq", //nolint:gosec // names from viewOf, values bound
		strings.Join(v.columns, ", "), v.table, strings.Join(where, " AND "))
	if page.Limit > 0 {
		q += " LIMIT " + strconv.Itoa(page.Limit+1) // one past the page says whether another follows
	}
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

// Append is facts/ledger's, not built here yet.
func (s *Store) Append(context.Context, []byte) (spec.Head, error) {
	return spec.Head{}, spec.ErrNotYet
}

// Subscribe is not built yet.
func (s *Store) Subscribe(context.Context, map[string]string, string) (<-chan spec.Fact, error) {
	return nil, spec.ErrNotYet
}

// Replicate is not built yet.
func (s *Store) Replicate(context.Context, string, string) (string, error) { return "", spec.ErrNotYet }

// Tombstone is not built yet.
func (s *Store) Tombstone(context.Context, string, string, string, string) error {
	return spec.ErrNotYet
}
