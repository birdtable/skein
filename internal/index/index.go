// Package index is skein's derived index: what skein has read
// of Claude's transcripts, the spool and its own ledger, each read once and
// kept, so a reader's cost follows what is live. It holds no truth of its
// own: the files stay the source (R5), and the index can be deleted at any
// time and built again from them.
//
// It is one SQLite file in WAL mode at $XDG_STATE_HOME/skein/index/, through
// a pure-Go driver, so the build stays CGO_ENABLED=0. This package is the
// only one that imports database/sql or the driver: everything else
// gets typed methods. Readers read it as it stands, any number at once; one
// writer at a time catches it up in a bounded Round, under a flock on
// index/lock, and a process that finds the lock held reads on. Hooks
// never touch it.
package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// File and Lock are this skein's index and its lock in the index's folder,
// named by its schema (#375): a skein of another version keeps its own, so
// a build run beside an installed release never moves the release's index,
// and neither waits on the other's lock.
var (
	File = fmt.Sprintf("index-%d.%d.db", Major, Minor)
	Lock = fmt.Sprintf("index-%d.%d.lock", Major, Minor)
)

// Shared is the one index every skein before #375 opened, whatever its
// version, beside its lock "lock". This skein never writes it: it is the
// release's that still opens it, and a seed for this one's (seedFrom).
const Shared = "index.db"

// Options are what a process opens the index with.
type Options struct {
	Machine  string // machine.toml's name: every source and session carries it
	KeepDays int    // a session's detail rows are kept this long; 0 is 400
	Pool     int    // read connections: 1 in a CLI, 2 in the view; 0 is 1
	// Format is the transcript parser's checkpoint format: a checkpoint of
	// another is not handed back.
	Format int
	// Steps and Messages are how many of a file's newest steps and messages
	// each way a Resume hands back in its Past, as the parser keeps them;
	// 0 is all of them.
	Steps, Messages int
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// ReadTimeout bounds each read; 0 is ReadTimeout. The tests set more
	// under the race detector, which runs the driver some 40 times slower.
	ReadTimeout time.Duration
}

// DefaultKeepDays is the retention when machine.toml sets none.
const DefaultKeepDays = 400

// An Index is the machine's index, opened once per process at the command
// root and passed down. Its connections open lazily: an index another
// process is making or rebuilding is opened on the next call.
type Index struct {
	dir string
	o   Options

	disk  string     // "local", or "unknown" for a file system go-files can't place (local.go)
	round sync.Mutex // one Round at a time in this process, refused at once rather than queued on the flock

	mu     sync.Mutex // guards what follows
	ready  bool
	ino    fileKey // index.db's device and inode when the pools were opened
	w      *sql.DB // the one write connection, opened on the first Round
	r      *sql.DB // the read pool, query_only
	ver    *sql.Conn
	upkept time.Time
	// warmed counts the read connections warm has readied, for the tests
	warmed int
	feeder *Feeder

	health health
}

// MachineName is this machine's name in the index while machine.toml names
// none (#223): its host name up to the first dot.
func MachineName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "local"
	}
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	return strings.ToLower(h)
}

// Dir is the index's folder under d's state folder: <state>/index. The
// folders are read once, where a command or a hook starts, and handed down
// (#3455); a zero Dirs is refused by name.
func Dir(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	return filepath.Join(d.State, "index"), nil
}

var errNoState = errors.New("skein's state folder is not known, so the index's is not")

// Open is the index in dir, made if it is missing. It never fails on
// ErrLocked: while another process holds the lock to make or rebuild it,
// the *Index it returns opens on a later call. ErrNotLocal, ErrSchema and
// any other failure are the caller's to report, reading raw (R9).
func Open(ctx context.Context, dir string, o Options) (*Index, error) {
	if o.KeepDays <= 0 {
		o.KeepDays = DefaultKeepDays
	}
	if o.Pool <= 0 {
		o.Pool = 1
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Machine == "" {
		o.Machine = MachineName()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	disk, err := local(dir, appdirs.Volume)
	if err != nil {
		return nil, err
	}
	x := &Index{dir: dir, o: o, disk: disk}
	if err := x.ensure(ctx, false); err != nil && !errors.Is(err, ErrLocked) {
		x.Close()
		return nil, err
	}
	return x, nil
}

// Close writes what its feeder holds, then closes the index's connections.
func (x *Index) Close() {
	if x == nil {
		return
	}
	x.mu.Lock()
	f := x.feeder
	x.mu.Unlock()
	if f != nil {
		f.close()
	}
	x.round.Lock()
	defer x.round.Unlock()
	x.mu.Lock()
	x.closePools()
	x.mu.Unlock()
}

// closePools closes the connections. The caller holds x.mu.
func (x *Index) closePools() {
	if x.ver != nil {
		_ = x.ver.Close()
		x.ver = nil
	}
	for _, db := range []*sql.DB{x.r, x.w} {
		if db != nil {
			_ = db.Close()
		}
	}
	x.r, x.w, x.ready = nil, nil, false
}

func (x *Index) path() string { return filepath.Join(x.dir, File) }

func (x *Index) now() time.Time { return x.o.Now() }

// ensure opens the read pool on a file of this schema, making or upgrading
// the file first when it needs it, under the lock; held is whether the
// caller already holds x.round. An index already open
// is checked with one stat: a file replaced under it is opened again.
func (x *Index) ensure(ctx context.Context, held bool) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.ready {
		k, err := keyOf(x.path())
		if err == nil && k == x.ino {
			return nil
		}
		x.closePools()
	}
	switch v, err := x.inspect(ctx); {
	case err != nil:
		return x.count(err)
	case v != current:
		if err := x.fix(ctx, held); err != nil {
			return x.count(err)
		}
	}
	return x.count(x.openPools(ctx))
}

// openPools opens the read pool and the connection Version reads, and
// opens the pool's Pool read connections now, left idle for the reads. The
// caller holds x.mu.
//
// A connection is opened here and never by a read: opening one (the
// SQLite open, the DSN's pragmas, the schema check) costs a thousand reads,
// 4 ms plain and 40 ms under the race detector on an idle machine, and a
// read's deadline (ReadTimeout) would pay it. Under load the
// first read of a fresh index ran out of its 2 s on the open alone, and
// said the index was behind or unread. For the same
// reason a read connection never expires while idle: one closed after a
// minute was opened again inside the next read's deadline.
func (x *Index) openPools(ctx context.Context) error {
	k, err := keyOf(x.path())
	if err != nil {
		return err
	}
	r := sql.OpenDB(connector{dsn: x.dsn(readDSN), check: true})
	r.SetMaxOpenConns(x.o.Pool + 1)
	r.SetMaxIdleConns(x.o.Pool + 1)
	ver, err := r.Conn(ctx)
	if err != nil {
		_ = r.Close()
		return classify(err)
	}
	if err := warm(ctx, r, x.o.Pool); err != nil {
		_ = ver.Close()
		_ = r.Close()
		return classify(err)
	}
	x.warmed += x.o.Pool
	x.r, x.ver, x.ino, x.ready = r, ver, k, true
	return nil
}

// warm opens n of r's connections at once, has each read the schema, and
// gives them back, so the pool holds n idle that a read takes without
// opening one or parsing the schema: SQLite parses the whole schema on a
// connection's first statement, which on a fresh connection cost the
// first read more than its query.
func warm(ctx context.Context, r *sql.DB, n int) error {
	conns := make([]*sql.Conn, 0, n)
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for range n {
		c, err := r.Conn(ctx)
		if err != nil {
			return err
		}
		conns = append(conns, c)
		var tables int
		if err := c.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&tables); err != nil {
			return err
		}
	}
	return nil
}

// writer is the one write connection, opened on the first Round. The
// caller holds the flock.
func (x *Index) writer() (*sql.DB, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.ready {
		return nil, ErrLocked
	}
	if x.w == nil {
		w := sql.OpenDB(connector{dsn: x.dsn(writeDSN), check: true})
		w.SetMaxOpenConns(1)
		w.SetMaxIdleConns(1)
		w.SetConnMaxIdleTime(time.Minute)
		x.w = w
	}
	return x.w, nil
}

// reader is a connection from the read pool, the context a read runs
// under, 2 s or the caller's own deadline when it is sooner,
// and the read, whose count says where the time went when the deadline
// passes. The caller closes the read.
func (x *Index) reader(ctx context.Context) (*sql.Conn, context.Context, *read, error) {
	rd := &read{x: x, start: time.Now()}
	if err := x.ensure(ctx, false); err != nil {
		return nil, ctx, rd, err
	}
	x.mu.Lock()
	r := x.r
	x.mu.Unlock()
	if r == nil {
		return nil, ctx, rd, ErrLocked
	}
	rd.ctx, rd.cancel = context.WithTimeout(ctx, x.readTimeout())
	rd.asked, rd.pool = time.Now(), r.Stats()
	conn, err := r.Conn(rd.ctx)
	if err != nil {
		return nil, rd.ctx, rd, rd.count(classify(err))
	}
	rd.conn, rd.got = conn, time.Now()
	return conn, rd.ctx, rd, nil
}

// readTimeout is Options.ReadTimeout, or ReadTimeout.
func (x *Index) readTimeout() time.Duration {
	if x.o.ReadTimeout > 0 {
		return x.o.ReadTimeout
	}
	return ReadTimeout
}

// ReadTimeout bounds every read, any busy wait included.
const ReadTimeout = 2 * time.Second

// Rebuild empties the index and makes it again in place, under the lock,
// after copying the old file aside: doctor --rebuild-index. The copy keeps
// the counts of transcripts Claude has since swept.
func (x *Index) Rebuild(ctx context.Context) error {
	x.round.Lock()
	defer x.round.Unlock()
	release, err := x.take()
	if err != nil {
		return x.count(err)
	}
	defer release()
	x.mu.Lock()
	defer x.mu.Unlock()
	x.closePools()
	if err := x.rebuild(ctx, fmt.Sprintf("v%d", Major)); err != nil {
		return x.count(err)
	}
	return x.count(x.openPools(ctx))
}
