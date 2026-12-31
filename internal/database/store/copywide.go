//go:build cgo

package store

// A table with wide rows is written out for a copy a range of its rows at a
// time. DuckDB writes a table out 2,048 rows and more at once whatever their
// width, and 2,048 rows of 128 KiB ask 256 MiB of a database given 96. Taken
// out of its bound, it fails the copy and may fail a write beside it.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	// wideValue is the longest value of a table that is written out whole:
	// 2,048 rows of it (exportRows) fit a database's default bound.
	wideValue = 4 << 10
	// rangeBytes is what the values of one range come to at most, unless one
	// row alone is more. Twice as much fitted the default bound of 96 MiB at
	// every width from 8 KiB to 4 MiB, and four times as much at none.
	rangeBytes = 8 << 20
)

// A segment is a run of a column's values as DuckDB stored them, by the rows
// [from, to), counted from the table's first stored one: the bytes of its
// longest value and of them all.
type segment struct {
	column                   string
	from, to, longest, total int64
}

// wideTables are the tables of tx's database that hold a value longer than
// wideValue, each with its segments of strings and bytes. A value updated
// since the database was last checkpointed may be missed.
func wideTables(ctx context.Context, tx *sql.Tx, tables []string) (map[string][]segment, error) {
	wide := map[string][]segment{}
	for _, t := range tables {
		segs, err := segmentsOf(ctx, tx, t)
		if err != nil {
			return nil, fmt.Errorf("read how wide the rows of %s are: %w", t, err)
		}
		for _, s := range segs {
			if s.longest > wideValue {
				wide[t] = segs
				break
			}
		}
	}
	return wide, nil
}

func segmentsOf(ctx context.Context, tx *sql.Tx, table string) (out []segment, err error) {
	// The function takes no bound value, and a segment's start is its row
	// group's own.
	//nolint:gosec // the name is one of the database's own tables, quoted twice: as a name and as the literal that holds it
	rs, err := tx.QueryContext(ctx, `WITH s AS (
			SELECT row_group_id, column_name, start, count, CAST(stats.max_string_length AS BIGINT) AS longest,
				CAST(stats.total_string_length AS BIGINT) AS total FROM pragma_storage_info(`+quoted(ident(table))+`)),
		g AS (SELECT row_group_id, max(start + count) AS n FROM s GROUP BY row_group_id),
		b AS (SELECT row_group_id, CAST(sum(n) OVER (ORDER BY row_group_id) - n AS BIGINT) AS base FROM g)
		SELECT column_name, base + start, base + start + count, longest, total FROM s JOIN b USING (row_group_id)
		WHERE longest > 0 ORDER BY 2, 1`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		var s segment
		if err := rs.Scan(&s.column, &s.from, &s.to, &s.longest, &s.total); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rs.Err()
}

// cuts are the rowids a table is cut at, above 0 and rising, so that the
// values between two come to rangeBytes at most, or are one row's. last is
// the table's last rowid. Rows past every segment show that DuckDB dropped a
// group of deleted rows, and the segments no longer say which rows they are:
// then each row is taken to be as wide as the table's widest could be.
func cuts(segs []segment, last int64) []int64 {
	var end int64
	longest := map[string]int64{}
	for _, s := range segs {
		end = max(end, s.to)
		longest[s.column] = max(longest[s.column], s.longest)
	}
	if last >= end {
		all := segment{to: last + 1}
		for _, l := range longest {
			all.longest += l
		}
		all.total = all.longest * all.to
		segs, end = []segment{all}, all.to
	}
	var out []int64
	for at := int64(0); ; {
		fit := sort.Search(int(end-at), func(n int) bool { return mostIn(segs, at, at+int64(n)+1) > rangeBytes })
		if at += int64(max(fit, 1)); at >= end {
			return out
		}
		out = append(out, at)
	}
}

// mostIn is the most the values of the rows [from, to) come to by segs.
func mostIn(segs []segment, from, to int64) (sum int64) {
	for _, s := range segs {
		if rows := min(to, s.to) - max(from, s.from); rows > 0 {
			sum += min(rows*s.longest, s.total)
		}
	}
	return sum
}

// exportWide is exportDatabase where wide are the wide ones of tables: the
// schema as EXPORT writes it, each table that is not wide whole, and each
// wide one in ranges, which the copy reads in again in the rows' order.
func exportWide(ctx context.Context, tx *sql.Tx, dir string, tables []string, wide map[string][]segment) error {
	if err := exportSchema(ctx, tx, dir); err != nil {
		return err
	}
	var load strings.Builder
	for i, t := range tables {
		ranges := []string{""}
		if segs := wide[t]; segs != nil {
			var last int64
			if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(rowid), 0) FROM `+ident(t)).Scan(&last); err != nil {
				return fmt.Errorf("read the last row of %s: %w", t, err)
			}
			// Together they are every row, whatever the segments say: the
			// first has no start and the last no end.
			from := ""
			ranges = nil
			for _, at := range cuts(segs, last) {
				ranges = append(ranges, " WHERE "+from+"rowid < "+strconv.FormatInt(at, 10))
				from = "rowid >= " + strconv.FormatInt(at, 10) + " AND "
			}
			ranges = append(ranges, strings.TrimSuffix(" WHERE "+from+"true", " WHERE true"))
		}
		for n, where := range ranges {
			file := quoted(filepath.Join(dir, fmt.Sprintf("%d-%d.parquet", i, n)))
			//nolint:gosec // COPY binds no parameter: a table's own name and a path, each quoted, and numbers
			if _, err := tx.ExecContext(ctx, `COPY (SELECT * FROM `+ident(t)+where+`) TO `+file+` (FORMAT parquet, ROW_GROUP_SIZE `+strconv.Itoa(exportRows)+`)`); err != nil {
				return fmt.Errorf("write %s out to %s: %w", t, dir, err)
			}
			load.WriteString("COPY " + ident(t) + " FROM " + file + " (FORMAT parquet);\n")
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Clean(dir), "load.sql"), []byte(load.String()), 0o600); err != nil { //nolint:forbidigo // EXPORT's own list of files in the copy's folder beside the database, read in and removed with it
		return fmt.Errorf("write the list of what the copy reads in: %w", err)
	}
	return nil
}

// exportSchema writes what makes tx's database, and none of its rows, to dir:
// EXPORT has no such option, so it is given an empty database made alike, in
// memory, which goes with the transaction where a step fails.
func exportSchema(ctx context.Context, tx *sql.Tx, dir string) error {
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT current_database()`).Scan(&name); err != nil {
		return err
	}
	for _, q := range []string{
		`ATTACH ':memory:' AS copy_schema`,
		`COPY FROM DATABASE ` + ident(name) + ` TO copy_schema (SCHEMA)`,
		`EXPORT DATABASE copy_schema TO ` + quoted(dir) + ` (FORMAT parquet)`,
		`DETACH copy_schema`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("write the database's schema out to %s: %w", dir, err)
		}
	}
	return nil
}

// ident is name as SQL names a table or a database, and quoted is s as a
// string literal: neither can be a bound value in the statements here.
func ident(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func quoted(s string) string   { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
