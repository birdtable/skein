//go:build cgo

package store

// A copy of a database, for a backup or a compaction, is made in two
// halves, so the copy's memory is never the database's. The database
// writes what one snapshot of it holds to Parquet files in a folder beside
// its file, row group by row group, in what its own bound gives it; then a
// second DuckDB, opened on the copy's file with a share of copyShares,
// reads them in and builds the copy's tables and keys. A primary key's
// index is built in memory and can't be spilled: copied into a database
// attached to the one it copies, it took that database's bound, and a
// machine's database of 3.2 million events ran out of its 128 MiB. One copy
// is made at a time, whichever database and whoever asked (copyTurn), so
// the widest of copyShares is the most that upkeep takes beside the databases.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// copyShares are the shares of the DuckDB that builds a copy, beside the
// database's own bound, for as long as the copy is made: the first is tried,
// and the next only where the copy does not fit it. A copy fills whatever it
// is given with the tables' blocks, which it can put away as it goes, so a
// 656 MB database's took 1,442 MB of the process under 1 GiB and 722 MB
// under 256 MiB. What it can't put away is its keys' indexes: the machine's
// database at the 512 MiB size limit, 3.2 million events, took between 256
// and 512 MiB. One thread reads it in: two took more processor time in every
// copy measured.
func copyShares() []spec.DatabaseShare {
	return []spec.DatabaseShare{{Threads: 1, Memory: 256 << 20}, {Threads: 1, Memory: 1 << 30}}
}

// copying holds the one copy under way in this process, of whichever
// database. A part file found under its name is so one a stopped process left.
var copying = make(chan struct{}, 1) //nolint:gochecknoglobals // one copy of one database at a time, whichever database

// copyTurn waits until no other copy is made, or ctx ends, and answers what
// gives the turn back. The caller holds nothing another copy or a close
// waits for.
func copyTurn(ctx context.Context) (func(), error) {
	select {
	case copying <- struct{}{}:
		return func() { <-copying }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for another backup or compaction to end: %w", ctx.Err())
	}
}

// exportSuffix names the folder, after the copy's file, that the database
// is written to on its way into the copy.
const exportSuffix = ".export"

// exportRows is the rows of one Parquet row group an export writes, one
// vector of DuckDB's. Each thread holds the group it writes whole, and in
// the rows' order more than one waits: at the 122,880 rows Parquet takes
// when unsaid, a table of 512-byte rows ran a database out of 96 MiB. At
// 2,048 one of 4 KiB rows fits it, and a table of wider ones is written a
// range of rows at a time (copywide.go).
const exportRows = 2048

// exportDatabase writes what tx's snapshot of its database holds, its
// tables, sequences and keys, to the folder dir as Parquet, in what the
// database's own bound gives it. The rows keep their order, which reads that
// settle a tie by rowid need (factpast.go), so PRESERVE_ORDER stays on.
func exportDatabase(ctx context.Context, tx *sql.Tx, dir string) error {
	tables, err := tableNames(ctx, tx)
	if err != nil {
		return fmt.Errorf("list the tables: %w", err)
	}
	wide, err := wideTables(ctx, tx, tables)
	if err != nil {
		return err
	}
	if len(wide) > 0 {
		return exportWide(ctx, tx, dir, tables, wide)
	}
	// EXPORT takes no bound value: the path is quoted as a string literal.
	if _, err := tx.ExecContext(ctx, "EXPORT DATABASE "+quoted(dir)+" (FORMAT parquet, ROW_GROUP_SIZE "+strconv.Itoa(exportRows)+")"); err != nil {
		return fmt.Errorf("write the database out to %s: %w", dir, err)
	}
	return nil
}

// startSequencesAt makes each sequence starts names begin, once dir is
// read into a copy, at its value there. EXPORT writes a sequence as one
// that starts at the value it would give next, as it is when the export
// reads it and not as the snapshot saw it, and DuckDB can neither set a
// sequence back to having given nothing nor drop one a column's default
// names, so the statement that makes it is written again. A sequence of
// starts that dir's schema.sql does not make refuses the copy.
func startSequencesAt(dir string, starts map[string]int64) error {
	if len(starts) == 0 {
		return nil
	}
	path := filepath.Join(filepath.Clean(dir), "schema.sql")
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read the copy's schema: %w", err)
	}
	lines := strings.Split(string(b), "\n")
	left := maps.Clone(starts)
	for i, l := range lines {
		name, ok := sequenceMade(l)
		if !ok {
			continue
		}
		start, ok := left[name]
		if !ok {
			continue
		}
		at := strings.LastIndex(l, " START ")
		end := strings.LastIndex(l, " NO CYCLE;")
		if end < 0 {
			end = strings.LastIndex(l, " CYCLE;")
		}
		if at < 0 || end < at {
			return fmt.Errorf("the copy's schema makes sequence %s with no start it can read: %s", name, l)
		}
		lines[i] = l[:at] + " START " + strconv.FormatInt(start, 10) + l[end:]
		delete(left, name)
	}
	for name := range left {
		return fmt.Errorf("the copy's schema does not make sequence %s", name)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil { //nolint:forbidigo,gosec // EXPORT's own schema in the copy's folder beside the database, read in and removed with it
		return fmt.Errorf("write the copy's schema: %w", err)
	}
	return nil
}

// sequenceMade is the name of the sequence line makes, as EXPORT writes it:
// bare or in double quotes.
func sequenceMade(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, "CREATE SEQUENCE ")
	if !ok {
		return "", false
	}
	if q, ok := strings.CutPrefix(rest, `"`); ok {
		var b strings.Builder
		for i := 0; i < len(q); i++ {
			if q[i] != '"' {
				b.WriteByte(q[i])
				continue
			}
			if i+1 < len(q) && q[i+1] == '"' {
				b.WriteByte('"')
				i++
				continue
			}
			return b.String(), true
		}
		return "", false
	}
	name, _, ok := strings.Cut(rest, " ")
	return name, ok
}

// importDatabase makes the database at part from what exportDatabase wrote
// to dir, and answers it open with all of it written to its file, which is
// whole once it is closed. It is built in the first of shares it fits: one
// that runs out of memory is removed and begun again in the next.
func importDatabase(ctx context.Context, part, dir string, shares []spec.DatabaseShare) (db *sql.DB, err error) {
	for i, share := range shares {
		if i > 0 {
			if err := removeCopy(part); err != nil {
				return nil, err
			}
		}
		if db, err = importWithin(ctx, part, dir, share); !errors.Is(err, spec.ErrDatabaseAtBound) {
			break
		}
	}
	return db, err
}

// importWithin is one try of importDatabase, in share.
func importWithin(ctx context.Context, part, dir string, share spec.DatabaseShare) (*sql.DB, error) {
	db, _, err := connectHot(ctx, part, share)
	if err != nil {
		return nil, err
	}
	// IMPORT takes no bound value: the path is quoted as a string literal.
	for _, q := range []string{"IMPORT DATABASE " + quoted(dir), "CHECKPOINT"} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return nil, errors.Join(fmt.Errorf("read the database into its copy: %w", err), closeBounded(part, closeWait+time.Second, db))
		}
	}
	return db, nil
}

// removeExport removes the folder a copy was written out to, where it is.
func removeExport(part string) error {
	dir := filepath.Clean(part + exportSuffix)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove the folder a copy was written out to: %w", err)
	}
	return nil
}
