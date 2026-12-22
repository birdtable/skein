//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/treesum"
	files "github.com/birdtable/go-files/write"
)

// An export is a folder under exports, beside the database, which is inside
// the one folder the database may write (offline):
//
//	exports/<name>/data/<table>.parquet  each table's rows
//	exports/<name>/data/manifest.json    the tables and their row counts
//	exports/<name>/sum.json              data's digest and listing (treesum)
//
// sum.json is written last, so a folder without it is not a whole export.
// A name handed to the root is joined with the system's own separator
// (filepath), which go-files' walk takes as clean on every system; sum.json's
// listing is treesum's, with a / on every system, so an export checks on a
// system other than the one that wrote it.
// The check says whether data is what sum.json pins. It is no lock: whoever
// can write the folder can write both again.
const (
	exportsFolder = "exports"
	dataFolder    = "data"
	manifestFile  = "manifest.json"
	sumFile       = "sum.json"
)

// exportCaps bounds the walk of an export's data, far above the record's
// count of tables; a database is as large as it is, so bytes are not bounded.
func exportCaps() treesum.Caps { return treesum.Caps{Entries: 4096, Bytes: 1<<63 - 1} }

// A Manifest is an export's tables, by name.
type Manifest struct {
	Tables []ExportedTable `json:"tables"`
}

// An ExportedTable is one table's file in data and the rows written to it.
type ExportedTable struct {
	Name string `json:"name"`
	File string `json:"file"`
	Rows int64  `json:"rows"`
}

type exportSum struct {
	Digest  string `json:"digest"`
	Listing string `json:"listing"`
}

// Export writes every table of the database to a Parquet file of its own, in
// a new folder name under exports beside the database, and answers that
// folder. The tables are read in one transaction. A name already taken is
// refused and left as it is; an export that fails takes its folder with it.
// Parquet keeps a duration to the millisecond.
func (s *Store) Export(ctx context.Context, name string) (dir string, m Manifest, err error) {
	if name == "." || name != filepath.Base(name) || !filepath.IsLocal(name) {
		return "", m, fmt.Errorf("export to %q: the name is one folder's, with no path in it", name)
	}
	var file sql.NullString
	if err := s.db.QueryRowContext(ctx,
		"SELECT path FROM duckdb_databases() WHERE database_name = current_database()").Scan(&file); err != nil {
		return "", m, fmt.Errorf("find the database's folder: %w", err)
	}
	if file.String == "" {
		return "", m, errors.New("export: a database in memory has no folder to export into")
	}
	home := filepath.Dir(file.String)
	root, err := os.OpenRoot(home)
	if err != nil {
		return "", m, fmt.Errorf("export: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err := root.Mkdir(exportsFolder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", m, fmt.Errorf("export: %w", err)
	}
	at := filepath.Join(exportsFolder, name)
	if err := root.Mkdir(at, 0o700); err != nil {
		return "", m, fmt.Errorf("export to %q: %w", name, err)
	}
	dir = filepath.Join(home, exportsFolder, name)
	if m, err = s.exportInto(ctx, root, at, filepath.Join(dir, dataFolder)); err != nil {
		return "", Manifest{}, errors.Join(fmt.Errorf("export to %q: %w", name, err), root.RemoveAll(at))
	}
	return dir, m, nil
}

// Export is Store's Export: it only reads the database, so it does not wait
// in the writer's queue.
func (w *Writer) Export(ctx context.Context, name string) (string, Manifest, error) {
	return w.s.Export(ctx, name)
}

// exportInto fills the export at at, beneath root, whose data folder is data.
func (s *Store) exportInto(ctx context.Context, root *os.Root, at, data string) (Manifest, error) {
	var m Manifest
	if err := root.Mkdir(filepath.Join(at, dataFolder), 0o700); err != nil {
		return m, err
	}
	m, err := s.copyTables(ctx, data)
	if err != nil {
		return m, err
	}
	if err := writeJSON(root, filepath.Join(at, dataFolder, manifestFile), m); err != nil {
		return m, err
	}
	digest, listing, err := treesum.Sum(root, filepath.Join(at, dataFolder), exportCaps())
	if err != nil {
		return m, err
	}
	return m, writeJSON(root, filepath.Join(at, sumFile), exportSum{Digest: digest, Listing: string(listing)})
}

// copyTables writes each table to its Parquet file in the folder data, all
// from one transaction's view of the database.
func (s *Store) copyTables(ctx context.Context, data string) (m Manifest, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return m, err
	}
	// It writes nothing to the database, so it is never committed.
	defer func() { err = errors.Join(err, tx.Rollback()) }()
	names, err := tableNames(ctx, tx)
	if err != nil {
		return m, err
	}
	for _, t := range names {
		f := t + ".parquet"
		q := fmt.Sprintf(`COPY "%s" TO '%s' (FORMAT parquet)`, // both quoted: COPY binds no parameter
			strings.ReplaceAll(t, `"`, `""`), strings.ReplaceAll(filepath.Join(data, f), "'", "''"))
		res, err := tx.ExecContext(ctx, q)
		if err != nil {
			return m, fmt.Errorf("copy the table %s: %w", t, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return m, fmt.Errorf("count the rows of %s: %w", t, err)
		}
		m.Tables = append(m.Tables, ExportedTable{Name: t, File: f, Rows: n})
	}
	return m, nil
}

func tableNames(ctx context.Context, tx *sql.Tx) (out []string, err error) {
	rs, err := tx.QueryContext(ctx, `SELECT table_name FROM information_schema.tables
		WHERE table_catalog = current_database() AND table_schema = 'main' AND table_type = 'BASE TABLE'
		ORDER BY table_name`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		var n string
		if err := rs.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rs.Err()
}

func writeJSON(root *os.Root, name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return files.FileIn(root, name, append(b, '\n'), files.Mode(0o600))
}

// CheckExport answers the manifest of the export in the folder dir, once its
// data is what its sum pins. A file changed, added or gone is an error that
// matches treesum.ErrDiffers.
func CheckExport(dir string) (m Manifest, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return m, fmt.Errorf("check the export: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	var sum exportSum
	if err := readJSON(root, sumFile, &sum); err != nil {
		return m, fmt.Errorf("check the export at %s: %w", dir, err)
	}
	if err := treesum.Check(root, dataFolder, exportCaps(), sum.Digest, []byte(sum.Listing)); err != nil {
		return m, fmt.Errorf("check the export at %s: %w", dir, err)
	}
	if err := readJSON(root, filepath.Join(dataFolder, manifestFile), &m); err != nil {
		return Manifest{}, fmt.Errorf("check the export at %s: %w", dir, err)
	}
	return m, nil
}

func readJSON(root *os.Root, name string, v any) error {
	b, err := root.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
