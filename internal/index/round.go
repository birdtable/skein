package index

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// HeadMax and StateMax are the leaf's, where a feeder reads them.
const (
	HeadMax  = fact.HeadMax
	StateMax = fact.StateMax
)

// Source kinds.
const (
	Transcript = fact.SourceTranscript
	Spool      = fact.SourceSpool
	Runs       = fact.SourceRuns
	RunLog     = fact.SourceRunLog
)

// A SourceID is a source's row: local to this machine's index.
type SourceID int64

// A FileID is a file as the index keys it: the leaf's, so a feeder names
// a file without importing the index.
type FileID = fact.FileID

// Identify is the open file's FileID: what the system calls it, read
// through go-files' fileid on Linux, macOS and Windows, and its head, as
// fact.Identify digests it.
func Identify(f *os.File, fi os.FileInfo) (FileID, error) {
	k, err := fileid.Of(f)
	if err != nil {
		return FileID{}, err
	}
	return fact.Identify(k.Dev, k.Ino, f, fi.Size())
}

// Stat is the file's key and size from its info alone, for what needs no
// head and has no open file. On Windows the info holds no volume or index,
// so Stat is an error there and Identify, which has the file, is the way.
func Stat(fi os.FileInfo) (FileID, error) {
	dev, ino, err := sysID(fi)
	if err != nil {
		return FileID{}, err
	}
	return FileID{Dev: dev, Ino: ino, Size: fi.Size()}, nil
}

// kind is id's source kind: Transcript when it names none.
func kind(id FileID) string {
	if id.Kind == "" {
		return Transcript
	}
	return id.Kind
}

// A Position is where the index stopped reading a file, and the parser's
// state there. Offset is what Advance compares against, not where a parse
// starts: a position with no usable state is parsed from 0.
type Position struct {
	Source  SourceID
	Offset  int64
	Format  int
	State   []byte
	HeadLen int
	// Past is what the rows hold of the file before Offset, read with the
	// state, when there is a state to go on from.
	Past fact.Past
}

// A Budget bounds a round: bytes parsed and time taken. A zero field is no
// bound. CLI: 64 MB, 2 s; a view's tick: 256 MB, 1 s; a rebuild: none.
type Budget struct {
	Bytes int64
	Time  time.Duration
}

// Spent is true when a bound of b is used up.
func (b Budget) Spent() bool { return b.Bytes < 0 || b.Time < 0 }

// Written is what a round committed: the sources it advanced, those that
// raced and rolled back alone, and the bytes advanced over.
type Written struct {
	Advanced, Raced []SourceID
	Bytes           int64
}

// A Tx is one round's write side.
type Tx interface {
	// Advance registers or finds the file, retires and remakes it when its
	// head no longer matches, moves its offset from from.Offset to to, only
	// if it is still there, and writes the facts and the new state, in one
	// savepoint. A raced source is ErrRaced and rolls back alone; the rest
	// of the round goes on.
	Advance(id FileID, path string, from Position, to int64, state []byte, f fact.Facts) error
	// Sweep retires every live source under the listed folders that is not
	// in seen and was not read since the walk at now: Claude swept it.
	Sweep(seen []FileID, under []string, now time.Time) error
	// At is where the index holds the file now, read under the round's
	// lock, so no other process moves it before Advance: 0 when it holds
	// none, or another file under the inode.
	At(id FileID) (int64, error)
	// Budget is what is left of the round: a bound used up is negative.
	Budget() Budget
}

// Round is the write side: one bounded parse-and-commit under the flock.
// feed is called with a Tx and must respect its Budget; what it advanced is
// committed when it returns nil, in one transaction, and nothing is when it
// returns an error. ErrLocked at once when another process, or another
// round in this one, holds the lock: nothing is parsed or written.
func (x *Index) Round(ctx context.Context, b Budget, feed func(Tx) error) (Written, error) {
	if !x.round.TryLock() {
		return Written{}, x.count(ErrLocked)
	}
	defer x.round.Unlock()
	if err := x.ensure(ctx, true); err != nil {
		return Written{}, err
	}
	start := x.now()
	if b.Time > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, b.Time)
		defer cancel()
	}
	release, err := x.take()
	if err != nil {
		return Written{}, x.count(err)
	}
	defer release()
	db, err := x.writer()
	if err != nil {
		return Written{}, x.count(err)
	}
	tx, err := db.BeginTx(ctx, nil) // BEGIN IMMEDIATE: _txlock
	if err != nil {
		return Written{}, x.count(err)
	}
	t := &round{x: x, ctx: ctx, tx: tx, b: b, start: start, stmts: map[string]*sql.Stmt{}, sessions: map[string]bool{}, agents: map[agentKey]bool{}}
	err = feed(t)
	if err == nil {
		err = t.nowWork()
	}
	if err == nil {
		err = t.settle()
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		_ = tx.Rollback()
		return Written{}, x.count(err)
	}
	x.committed()
	x.upkeep(ctx)
	return t.w, nil
}

type round struct {
	x     *Index
	ctx   context.Context
	tx    *sql.Tx
	b     Budget
	start time.Time
	w     Written

	stmts    map[string]*sql.Stmt // closed with the transaction
	sessions map[string]bool      // sessions made sure of this round
	calls    []string             // calls whose prompt may be in no file read yet
	prompts  []string             // prompts whose SendMessage may be in no file read yet
	agents   map[agentKey]bool    // agents whose NOW lines or sessions this round wrote
}

// agentKey is a roster agent: its project and its name.
type agentKey struct{ project, agent string }

// Budget is Tx.Budget.
func (t *round) Budget() Budget {
	var left Budget
	if t.b.Bytes > 0 {
		left.Bytes = t.b.Bytes - t.w.Bytes
		if left.Bytes == 0 {
			left.Bytes = -1
		}
	}
	if t.b.Time > 0 {
		left.Time = t.b.Time - t.x.now().Sub(t.start)
		if left.Time == 0 {
			left.Time = -1
		}
	}
	return left
}

// prepared is q prepared once in the round: the write pool's one
// connection is the transaction's, so a statement is prepared on it.
func (t *round) prepared(q string) (*sql.Stmt, error) {
	if st, ok := t.stmts[q]; ok {
		return st, nil
	}
	st, err := t.tx.PrepareContext(t.ctx, q)
	if err != nil {
		return nil, fmt.Errorf("preparing %.40q: %w", q, err)
	}
	t.stmts[q] = st
	return st, nil
}

// exec runs one of sql.go's statements in the round.
func (t *round) exec(q string, args ...any) (sql.Result, error) {
	st, err := t.prepared(q)
	if err != nil {
		return nil, err
	}
	return st.ExecContext(t.ctx, args...)
}

func (t *round) queryRow(q string, args ...any) (*sql.Row, error) {
	st, err := t.prepared(q)
	if err != nil {
		return nil, err
	}
	return st.QueryRowContext(t.ctx, args...), nil
}

// At is Tx.At.
func (t *round) At(id FileID) (int64, error) {
	row, err := t.queryRow(stSourceFind, sql.Named("machine", t.x.o.Machine), sql.Named("dev", int64(id.Dev)), sql.Named("ino", int64(id.Ino))) //nolint:gosec // SQLite's integers; a device and an inode fit
	if err != nil {
		return 0, t.x.count(err)
	}
	var sid SourceID
	var off int64
	var hl int
	var hs []byte
	switch err := row.Scan(&sid, &off, &hl, &hs); {
	case errors.Is(err, sql.ErrNoRows):
		return 0, nil
	case err != nil:
		return 0, t.x.count(err)
	case !id.Matches(hl, hs):
		return 0, nil
	}
	return off, nil
}

// Advance is Tx.Advance.
func (t *round) Advance(id FileID, path string, from Position, to int64, state []byte, f fact.Facts) error {
	if _, err := t.tx.ExecContext(t.ctx, "SAVEPOINT src"); err != nil {
		return t.x.count(err)
	}
	sid, err := t.advance(id, path, from, to, state, f)
	if err != nil {
		if _, rerr := t.tx.ExecContext(t.ctx, "ROLLBACK TO src"); rerr != nil {
			return t.x.count(rerr)
		}
		if _, rerr := t.tx.ExecContext(t.ctx, "RELEASE src"); rerr != nil {
			return t.x.count(rerr)
		}
		if errors.Is(err, ErrRaced) {
			t.w.Raced = append(t.w.Raced, sid)
		}
		return t.x.count(err)
	}
	if _, err := t.tx.ExecContext(t.ctx, "RELEASE src"); err != nil {
		return t.x.count(err)
	}
	t.w.Advanced = append(t.w.Advanced, sid)
	t.w.Bytes += max(to-from.Offset, 0)
	return nil
}

func (t *round) advance(id FileID, path string, from Position, to int64, state []byte, f fact.Facts) (SourceID, error) {
	now := ms(t.x.now())
	machine := t.x.o.Machine
	var sid SourceID
	var off int64
	var hl int
	var hs []byte
	row, err := t.queryRow(stSourceFind, sql.Named("machine", machine), sql.Named("dev", int64(id.Dev)), sql.Named("ino", int64(id.Ino))) //nolint:gosec // SQLite's integers; a device and an inode fit
	if err != nil {
		return 0, err
	}
	switch err := row.Scan(&sid, &off, &hl, &hs); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return 0, err
	case !id.Matches(hl, hs):
		if _, err := t.exec(stSourceRetire, sql.Named("id", sid), sql.Named("now", now)); err != nil {
			return 0, err
		}
	}
	row, err = t.queryRow(stSourceUpsert, sql.Named("machine", machine), sql.Named("kind", kind(id)),
		sql.Named("dev", int64(id.Dev)), sql.Named("ino", int64(id.Ino)), //nolint:gosec // as above
		sql.Named("head_len", id.HeadLen), sql.Named("head_sum", id.HeadSum[:]), sql.Named("path", path), sql.Named("now", now))
	if err != nil {
		return 0, err
	}
	if err := row.Scan(&sid, &off, &hl, &hs); err != nil {
		return 0, err
	}
	res, err := t.exec(stSourceAdvance, sql.Named("to", to), sql.Named("size", id.Size), sql.Named("now", now),
		sql.Named("id", sid), sql.Named("from", from.Offset))
	if err != nil {
		return sid, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return sid, fmt.Errorf("%w: %s at %d, not %d", ErrRaced, path, off, from.Offset)
	}
	if err := t.facts(sid, f); err != nil {
		return sid, err
	}
	return sid, t.checkpoint(sid, state)
}

// checkpoint keeps the parser's state, written only when it changed. One
// over StateMax is dropped, and the source is parsed again from its start
// next round: its offset moved, and Resume finds no state.
func (t *round) checkpoint(sid SourceID, state []byte) error {
	if state == nil || len(state) > StateMax {
		if _, err := t.exec(stCheckpointDrop, sql.Named("id", sid)); err != nil {
			return err
		}
		if state != nil {
			_ = t.x.count(fmt.Errorf("%w: %d bytes", ErrState, len(state)))
		}
		return nil
	}
	sum := sha256.Sum256(state)
	_, err := t.exec(stCheckpoint, sql.Named("id", sid), sql.Named("format", t.x.o.Format), sql.Named("state", state), sql.Named("sum", sum[:]))
	return err
}

// session makes sure a session referenced from another file has a row, so
// a fact can refer to it before that file is read: a stub, which the
// session's own fact fills.
func (t *round) session(sid SourceID, id string, at time.Time) error {
	if id == "" || t.sessions[id] {
		return nil
	}
	t.sessions[id] = true
	_, err := t.exec(stSessionStub, sql.Named("id", id), sql.Named("machine", t.x.o.Machine), sql.Named("source", sid), sql.Named("at", ms(at)))
	return err
}

// span is the minutes a session's facts touched this advance.
type span struct{ lo, hi int64 }

func (s *span) add(at time.Time) {
	m := ms(at) / 60000 * 60000
	if s.hi == 0 || m < s.lo {
		s.lo = m
	}
	s.hi = max(s.hi, m+60000)
}

func (t *round) facts(sid SourceID, f fact.Facts) error {
	touched := map[string]*span{}
	touch := func(session string, at time.Time) {
		s := touched[session]
		if s == nil {
			s = &span{}
			touched[session] = s
		}
		s.add(at)
	}
	// sessions first, so a fact's session is its own row and not a stub
	for _, write := range []func(SourceID, fact.Facts, func(string, time.Time)) error{
		t.sessionsOf, t.promptsOf, t.callsOf, t.actionsOf, t.messagesOf, t.compactionsOf, t.failuresOf, t.totalsOf, t.eventsOf, t.workOf, t.outcomesOf, t.commitsOf, t.prsOf, t.ledgerOf,
		t.receivedOf, t.backgroundsOf, t.startsOf, t.nowLinesOf, t.jobTakesOf, t.forgeCallsOf,
	} {
		if err := write(sid, f, touch); err != nil {
			return err
		}
	}
	for s, sp := range touched {
		args := []any{sql.Named("s", s), sql.Named("lo", sp.lo), sql.Named("hi", sp.hi)}
		if _, err := t.exec(stMinutesClear, args...); err != nil {
			return err
		}
		if _, err := t.exec(stMinutesFill, args...); err != nil {
			return fmt.Errorf("minutes of %s: %w", s, err)
		}
	}
	return nil
}

func (t *round) sessionsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	machine := t.x.o.Machine
	for _, s := range f.Sessions {
		if err := t.session(sid, s.Parent, s.StartedAt); err != nil {
			return err
		}
		t.sessions[s.ID] = true
		if err := t.agentOf(s.ID); err != nil { // the agent it had, if this changes it
			return err
		}
		if _, err := t.exec(stSession, sql.Named("id", s.ID), sql.Named("machine", machine), sql.Named("kind", s.Kind),
			sql.Named("source", sid), sql.Named("project", str(s.Project)), sql.Named("agent", str(s.Agent)),
			sql.Named("parent", str(s.Parent)), sql.Named("started", ms(s.StartedAt)), sql.Named("ended", msOr(s.EndedAt)),
			sql.Named("end", str(s.End)), sql.Named("exit", s.Exit)); err != nil {
			return fmt.Errorf("session %s: %w", s.ID, err)
		}
		if err := t.agentOf(s.ID); err != nil {
			return err
		}
	}
	return nil
}

// agentOf marks the agent a main session belongs to, if it names one, for
// nowWork: its start and end bound the work its NOW lines put on it.
func (t *round) agentOf(session string) error {
	row, err := t.queryRow(stSessionAgent, sql.Named("id", session))
	if err != nil {
		return err
	}
	var k agentKey
	err = row.Scan(&k.project, &k.agent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session %s's agent: %w", session, err)
	}
	t.agents[k] = true
	return nil
}

// nowWork writes again the now_work rows of each agent this round wrote
// NOW lines or sessions for, so now_work stays what now_work_v says.
func (t *round) nowWork() error {
	for k := range t.agents {
		args := []any{sql.Named("project", k.project), sql.Named("agent", k.agent)}
		if _, err := t.exec(stNowWorkClear, args...); err != nil {
			return err
		}
		if _, err := t.exec(stNowWorkFill, args...); err != nil {
			return fmt.Errorf("now_work of %s in %s: %w", k.agent, k.project, err)
		}
	}
	return nil
}

func (t *round) promptsOf(sid SourceID, f fact.Facts, touch func(string, time.Time)) error {
	for _, p := range f.Prompts {
		if err := t.session(sid, p.Session, p.At); err != nil {
			return err
		}
		if _, err := t.exec(stPrompt, sql.Named("id", p.ID), sql.Named("session", p.Session), sql.Named("at", ms(p.At)),
			sql.Named("origin", p.Origin), sql.Named("mode", str(p.PermissionMode)), sql.Named("from_action", str(p.FromAction)),
			sql.Named("source", sid), sql.Named("offset", p.Offset)); err != nil {
			return fmt.Errorf("prompt %s: %w", p.ID, err)
		}
		if p.FromAction != "" {
			t.prompts = append(t.prompts, p.ID)
		}
		touch(p.Session, p.At)
	}
	return nil
}

func (t *round) callsOf(sid SourceID, f fact.Facts, touch func(string, time.Time)) error {
	for _, c := range f.Calls {
		if err := t.session(sid, c.Session, c.At); err != nil {
			return err
		}
		var dur any
		if c.Duration != nil {
			dur = c.Duration.Milliseconds()
		}
		if _, err := t.exec(stCall, sql.Named("id", c.ID), sql.Named("session", c.Session), sql.Named("seq", c.Seq),
			sql.Named("prompt", str(c.Prompt)), sql.Named("at", ms(c.At)), sql.Named("model", c.Model),
			sql.Named("requested", str(c.RequestedModel)), sql.Named("effort", str(c.Effort)), sql.Named("tier", str(c.ServiceTier)),
			sql.Named("speed", str(c.Speed)), sql.Named("sidechain", c.Sidechain), sql.Named("branch", str(c.Branch)),
			sql.Named("stop", str(c.StopReason)), sql.Named("duration", dur), sql.Named("in", c.In), sql.Named("out", c.Out),
			sql.Named("thinking", c.Thinking), sql.Named("cache_read", c.CacheRead), sql.Named("cache_5m", c.Cache5m),
			sql.Named("cache_1h", c.Cache1h), sql.Named("web", c.WebSearches), sql.Named("source", sid), sql.Named("offset", c.Offset)); err != nil {
			return fmt.Errorf("call %s: %w", c.ID, err)
		}
		if c.Prompt != "" {
			t.calls = append(t.calls, c.ID)
		}
		touch(c.Session, c.At)
	}
	return nil
}

func (t *round) actionsOf(sid SourceID, f fact.Facts, touch func(string, time.Time)) error {
	for _, a := range f.Actions {
		for _, s := range []string{a.Session, a.Spawned} {
			if err := t.session(sid, s, a.At); err != nil {
				return err
			}
		}
		var sum any
		if a.TargetSum != nil {
			sum = a.TargetSum
		}
		if _, err := t.exec(stAction, sql.Named("id", a.ID), sql.Named("call", a.Call), sql.Named("session", a.Session),
			sql.Named("at", ms(a.At)), sql.Named("tool", a.Tool), sql.Named("mcp", str(a.MCPServer)), sql.Named("target", str(a.Target)),
			sql.Named("target_sum", sum), sql.Named("async", a.Async), sql.Named("task", str(a.Task)), sql.Named("ok", a.OK),
			sql.Named("ended", msOr(a.EndedAt)), sql.Named("result_offset", a.ResultOffset), sql.Named("result_bytes", a.ResultBytes),
			sql.Named("spawned", str(a.Spawned)), sql.Named("source", sid), sql.Named("offset", a.Offset)); err != nil {
			return fmt.Errorf("action %s: %w", a.ID, err)
		}
		touch(a.Session, a.At)
	}
	return nil
}

func (t *round) messagesOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, m := range f.Messages {
		if err := t.session(sid, m.To, m.DeliveredAt); err != nil {
			return err
		}
		var lineBytes any
		if m.LineBytes > 0 {
			lineBytes = m.LineBytes
		}
		if _, err := t.exec(stMessage, sql.Named("action", m.Action), sql.Named("to", str(m.To)),
			sql.Named("delivered", msOr(m.DeliveredAt)), sql.Named("bytes", m.Bytes), sql.Named("to_name", str(m.ToName)),
			sql.Named("summary", str(m.Summary)), sql.Named("text_sum", str(m.TextSum)), sql.Named("msg_id", str(m.MsgID)),
			sql.Named("ok", m.OK), sql.Named("line_bytes", lineBytes)); err != nil {
			return fmt.Errorf("message %s: %w", m.Action, err)
		}
	}
	return nil
}

func (t *round) receivedOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, r := range f.Received {
		if err := t.session(sid, r.Session, r.At); err != nil {
			return err
		}
		if _, err := t.exec(stReceived, sql.Named("source", sid), sql.Named("offset", r.Offset), sql.Named("seq", r.Seq),
			sql.Named("session", str(r.Session)), sql.Named("at", ms(r.At)), sql.Named("from", str(r.From)), sql.Named("text_sum", str(r.TextSum)),
			sql.Named("msg_id", str(r.MsgID)), sql.Named("line_bytes", r.LineBytes)); err != nil {
			return fmt.Errorf("received at %d: %w", r.Offset, err)
		}
	}
	return nil
}

func (t *round) backgroundsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, b := range f.Backgrounds {
		if err := t.session(sid, b.Session, b.At); err != nil {
			return err
		}
		if _, err := t.exec(stBackground, sql.Named("action", b.Action), sql.Named("session", str(b.Session)), sql.Named("kind", b.Kind),
			sql.Named("what", str(b.What)), sql.Named("at", ms(b.At)), sql.Named("ended", msOr(b.EndedAt)), sql.Named("status", b.Status),
			sql.Named("tokens", b.Tokens), sql.Named("async", b.Async), sql.Named("task", str(b.Task)),
			sql.Named("source", sid), sql.Named("offset", b.Offset)); err != nil {
			return fmt.Errorf("background %s: %w", b.Action, err)
		}
	}
	return nil
}

func (t *round) startsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, s := range f.Starts {
		if _, err := t.exec(stStart, sql.Named("source", sid), sql.Named("offset", s.Offset), sql.Named("at", ms(s.At))); err != nil {
			return fmt.Errorf("start at %d: %w", s.Offset, err)
		}
	}
	return nil
}

func (t *round) compactionsOf(sid SourceID, f fact.Facts, touch func(string, time.Time)) error {
	for _, c := range f.Compactions {
		if err := t.session(sid, c.Session, c.At); err != nil {
			return err
		}
		if _, err := t.exec(stCompaction, sql.Named("source", sid), sql.Named("offset", c.Offset), sql.Named("session", c.Session),
			sql.Named("at", ms(c.At)), sql.Named("trigger", str(c.Trigger)), sql.Named("pre", c.PreTokens),
			sql.Named("post", c.PostTokens), sql.Named("dropped", c.Dropped)); err != nil {
			return fmt.Errorf("compaction at %d: %w", c.Offset, err)
		}
		touch(c.Session, c.At)
	}
	return nil
}

func (t *round) failuresOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, x := range f.Failures {
		if err := t.session(sid, x.Session, x.At); err != nil {
			return err
		}
		if _, err := t.exec(stFailure, sql.Named("source", sid), sql.Named("offset", x.Offset), sql.Named("session", x.Session),
			sql.Named("at", ms(x.At)), sql.Named("kind", x.Kind), sql.Named("detail", str(x.Detail))); err != nil {
			return fmt.Errorf("failure at %d: %w", x.Offset, err)
		}
	}
	return nil
}

func (t *round) totalsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, x := range f.Totals {
		if err := t.session(sid, x.Session, x.At); err != nil {
			return err
		}
		if _, err := t.exec(stTotal, sql.Named("session", x.Session), sql.Named("model", x.Model), sql.Named("in", x.In),
			sql.Named("out", x.Out), sql.Named("thinking", x.Thinking), sql.Named("cache_read", x.CacheRead),
			sql.Named("cache_write", x.CacheWrite), sql.Named("web", x.WebSearches), sql.Named("cost", x.CostUSD),
			sql.Named("added", x.LinesAdded), sql.Named("removed", x.LinesRemoved), sql.Named("api", x.APIMillis),
			sql.Named("api_nr", x.APIMillisNoRetry), sql.Named("tool", x.ToolMillis), sql.Named("at", ms(x.At)),
			sql.Named("source", sid), sql.Named("offset", x.Offset)); err != nil {
			return fmt.Errorf("totals of %s: %w", x.Session, err)
		}
	}
	return nil
}

func (t *round) eventsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, e := range f.Events {
		if _, err := t.exec(stEvent, sql.Named("source", sid), sql.Named("offset", e.Offset), sql.Named("at", ms(e.At)),
			sql.Named("session", e.Session), sql.Named("project", str(e.Project)), sql.Named("agent", str(e.Agent)),
			sql.Named("kind", e.Kind), sql.Named("detail", str(e.Detail))); err != nil {
			return fmt.Errorf("event at %d: %w", e.Offset, err)
		}
	}
	return nil
}

func (t *round) forgeCallsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, c := range f.ForgeCalls {
		if _, err := t.exec(stForgeCall, sql.Named("source", sid), sql.Named("offset", c.Offset), sql.Named("at", ms(c.At)),
			sql.Named("project", c.Project), sql.Named("agent", c.Agent), sql.Named("api", c.API), sql.Named("write", c.Write)); err != nil {
			return fmt.Errorf("forge call at %d: %w", c.Offset, err)
		}
	}
	return nil
}

func (t *round) workOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, w := range f.Work {
		if err := t.session(sid, w.Session, w.At); err != nil {
			return err
		}
		args := []any{sql.Named("s", w.Session), sql.Named("how", w.How), sql.Named("at", ms(w.At))}
		if _, err := t.exec(stWorkClose, args...); err != nil {
			return fmt.Errorf("work at %d: %w", w.Offset, err)
		}
		if _, err := t.exec(stWork, append(args, sql.Named("ticket", w.Ticket), sql.Named("source", sid), sql.Named("offset", w.Offset))...); err != nil {
			return fmt.Errorf("work at %d: %w", w.Offset, err)
		}
	}
	return nil
}

func (t *round) outcomesOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	machine := t.x.o.Machine
	for _, o := range f.Outcomes {
		if _, err := t.exec(stOutcome, sql.Named("ticket", o.Ticket), sql.Named("at", ms(o.At)), sql.Named("kind", o.Kind),
			sql.Named("ref", o.Ref), sql.Named("machine", machine), sql.Named("source", sid), sql.Named("offset", o.Offset)); err != nil {
			return fmt.Errorf("outcome at %d: %w", o.Offset, err)
		}
	}
	return nil
}

func (t *round) commitsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, c := range f.Commits {
		if err := t.session(sid, c.Session, c.At); err != nil {
			return err
		}
		if _, err := t.exec(stCommit, sql.Named("ref", c.Ref), sql.Named("ticket", str(c.Ticket)), sql.Named("session", str(c.Session)),
			sql.Named("at", ms(c.At)), sql.Named("files", c.Files), sql.Named("added", c.Added), sql.Named("removed", c.Removed),
			sql.Named("source", sid), sql.Named("offset", c.Offset)); err != nil {
			return fmt.Errorf("commit %s: %w", c.Ref, err)
		}
	}
	return nil
}

func (t *round) prsOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, p := range f.PRs {
		if err := t.session(sid, p.Session, p.At); err != nil {
			return err
		}
		if _, err := t.exec(stPR, sql.Named("repo", p.Repo), sql.Named("number", p.Number), sql.Named("ticket", str(p.Ticket)),
			sql.Named("session", str(p.Session)), sql.Named("at", ms(p.At)), sql.Named("source", sid), sql.Named("offset", p.Offset)); err != nil {
			return fmt.Errorf("pr %s#%d: %w", p.Repo, p.Number, err)
		}
	}
	return nil
}

func (t *round) jobTakesOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, k := range f.JobTakes {
		if _, err := t.exec(stJobTake, sql.Named("source", sid), sql.Named("offset", k.Offset), sql.Named("project", str(k.Project)),
			sql.Named("by", str(k.By)), sql.Named("job", k.Job), sql.Named("command", k.Command),
			sql.Named("started", ms(k.StartedAt)), sql.Named("ended", ms(k.EndedAt)), sql.Named("waited", k.WaitedS)); err != nil {
			return fmt.Errorf("job take at %d: %w", k.Offset, err)
		}
	}
	return nil
}

func (t *round) ledgerOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, k := range f.SkeinActions {
		if _, err := t.exec(stSkeinAction, sql.Named("source", sid), sql.Named("offset", k.Offset), sql.Named("at", ms(k.At)),
			sql.Named("project", str(k.Project)), sql.Named("agent", str(k.Agent)), sql.Named("action", k.Action),
			sql.Named("reason", str(k.Reason)), sql.Named("by", str(k.By)), sql.Named("exit", k.Exit), sql.Named("config", str(k.Config))); err != nil {
			return fmt.Errorf("ledger line at %d: %w", k.Offset, err)
		}
	}
	return nil
}

func (t *round) nowLinesOf(sid SourceID, f fact.Facts, _ func(string, time.Time)) error {
	for _, n := range f.RunNows {
		t.agents[agentKey{n.Project, n.Agent}] = true
		if _, err := t.exec(stNowLine, sql.Named("source", sid), sql.Named("offset", n.Offset), sql.Named("at", ms(n.At)),
			sql.Named("project", n.Project), sql.Named("agent", n.Agent), sql.Named("ticket", str(n.Ticket))); err != nil {
			return fmt.Errorf("NOW line at %d: %w", n.Offset, err)
		}
	}
	return nil
}

// settle drops, before the commit, a reference this round wrote to a
// prompt or an action no file read so far holds: a deferred key that can't
// be met fails the whole round at its commit, and the next one, for ever.
func (t *round) settle() error {
	for _, id := range t.calls {
		if _, err := t.exec(stSettleCall, sql.Named("id", id)); err != nil {
			return err
		}
	}
	for _, id := range t.prompts {
		if _, err := t.exec(stSettlePrompt, sql.Named("id", id)); err != nil {
			return err
		}
	}
	return nil
}

// Sweep is Tx.Sweep.
func (t *round) Sweep(seen []FileID, under []string, now time.Time) error {
	keep := make(map[fileKey]bool, len(seen))
	for _, id := range seen {
		keep[fileKey{id.Dev, id.Ino}] = true
	}
	st, err := t.prepared(stSourcesLive)
	if err != nil {
		return err
	}
	rows, err := st.QueryContext(t.ctx, sql.Named("machine", t.x.o.Machine))
	if err != nil {
		return t.x.count(err)
	}
	var gone []SourceID
	for rows.Next() {
		var l live
		if err := rows.Scan(&l.id, &l.dev, &l.ino, &l.path, &l.offset, &l.read); err != nil {
			_ = rows.Close()
			return t.x.count(err)
		}
		if !keep[fileKey{uint64(l.dev), uint64(l.ino)}] && within(l.path, under) && l.read < ms(now) { //nolint:gosec // stored from uint64
			gone = append(gone, l.id)
		}
	}
	if err := rows.Close(); err != nil {
		return t.x.count(err)
	}
	for _, id := range gone {
		if _, err := t.exec(stSourceRetire, sql.Named("id", id), sql.Named("now", ms(now))); err != nil {
			return t.x.count(err)
		}
	}
	return nil
}

// A live source, as stSourcesLive reads it.
type live struct {
	id       SourceID
	dev, ino int64
	path     string
	offset   int64
	read     int64
}

// within is whether path is in one of the folders.
func within(path string, folders []string) bool {
	for _, f := range folders {
		f = filepath.Clean(f)
		if path == f || strings.HasPrefix(path, f+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// ms is t in Unix milliseconds, every *_at's unit.
func ms(t time.Time) int64 { return t.UnixMilli() }

// msOr is t in Unix milliseconds, or NULL for the zero time.
func msOr(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

// str is s, or NULL for "".
func str(s string) any {
	if s == "" {
		return nil
	}
	return s
}
