package index

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/fileid"
	"github.com/birdtable/go-files/lock"
	"modernc.org/sqlite" // the driver, pure Go
)

// The pragmas each connection opens with. Every connection
// waits up to 250 ms for a lock, the writer's too: the index lock serialises
// writers, but SQLite takes a lock outside it for a moment, when a
// process's last connection checkpoints the log on close and when the
// first to open recovers it. A rogue writer still fails within the wait,
// well inside a round's budget; a 5 s wait made a deadline a lie (rule 4).
const (
	common   = "_pragma=synchronous(NORMAL)&_pragma=cache_size(-4000)&_pragma=temp_store(MEMORY)&" + wait
	wait     = "_pragma=busy_timeout(250)"
	readDSN  = common + "&_query_only=1"
	writeDSN = common + "&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)" +
		"&_pragma=journal_size_limit(67108864)&_txlock=immediate"
	plainDSN = wait
)

func (x *Index) dsn(q string) string { return uri(x.path()) + "?" + q }

// uri is path as a file: URI, which SQLite decodes: a '#' or '?' in a
// folder's name would end the path there.
func uri(path string) string {
	return "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
}

// drv is the driver, opened through connector so each connection is
// checked before any statement of the index's runs on it.
var drv driver.Driver = &sqlite.Driver{}

// A connector opens connections to the index; with check, each is refused
// unless the file is skein's index of this schema.
type connector struct {
	dsn   string
	check bool
}

// Driver is the driver connector opens with.
func (c connector) Driver() driver.Driver { return drv }

// Connect opens a connection, checked when c says so.
func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := drv.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	if !c.check {
		return conn, nil
	}
	app, err := pragma(ctx, conn, "application_id")
	if err == nil {
		var v int64
		v, err = pragma(ctx, conn, "user_version")
		if err == nil && (app != applicationID || v != schemaVersion) {
			err = fmt.Errorf("%w: application_id %#x, user_version %d, and this skein reads %d", ErrSchema, app, v, schemaVersion)
		}
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// pragma is one integer pragma, read on a driver connection.
func pragma(ctx context.Context, conn driver.Conn, name string) (int64, error) {
	q, ok := conn.(driver.QueryerContext)
	if !ok {
		return 0, errors.New("the driver's connection cannot query")
	}
	rows, err := q.QueryContext(ctx, "PRAGMA "+name, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	v := make([]driver.Value, 1)
	if err := rows.Next(v); err != nil {
		if errors.Is(err, io.EOF) {
			return 0, fmt.Errorf("PRAGMA %s returned nothing", name)
		}
		return 0, err
	}
	n, ok := v[0].(int64)
	if !ok {
		return 0, fmt.Errorf("PRAGMA %s returned %T", name, v[0])
	}
	return n, nil
}

// A fileKey is a file's device and inode.
type fileKey struct{ dev, ino uint64 }

// keyOf is the key of the file at path, read from the open file through
// go-files' fileid, so it holds on Windows too: one open where a
// stat was, once per round's check of the index.
func keyOf(path string) (fileKey, error) {
	f, err := os.Open(path) //nolint:gosec // the index's own file
	if err != nil {
		return fileKey{}, err
	}
	defer f.Close() //nolint:errcheck // read only
	id, err := fileid.Of(f)
	return fileKey{id.Dev, id.Ino}, err
}

// take takes index/lock through go-files lock, or is ErrLocked at once
// when another process holds it. lock.Take opens the file with no link
// followed and reads its name again once held, so a file unlinked or
// replaced while it was taken locks nothing and is an error, not Held, and
// the round tries again next time. An older skein's hand-taken
// exclusive lock on the same path is the same system lock, so the two keep
// each other out whichever holds it. The caller holds x.round.
func (x *Index) take() (func(), error) {
	l, err := lock.Take(filepath.Join(x.dir, Lock), "")
	if lock.IsHeld(err) {
		return nil, ErrLocked
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = l.Release() }, nil
}
