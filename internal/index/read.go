package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

// Reader is the read side: any number at once, in any process, on
// query-only connections, each call bounded by Options.ReadTimeout.
type Reader interface {
	// Resume is where the index stopped reading the file, and the parser's
	// state there; false when it holds no state to go on from. An offset
	// past the file's size, or a head that no longer matches, is nothing
	// held.
	Resume(ctx context.Context, id FileID) (Position, bool, error)
	// Version is the index's change counter: equal while nothing was
	// written.
	Version(ctx context.Context) (int64, error)
	Usage(ctx context.Context, q UsageQuery) (UsageResult, error)
	Sessions(ctx context.Context, q SessionQuery) ([]Session, error)
	Actions(ctx context.Context, q ActionQuery) ([]Action, error)
	Events(ctx context.Context, q EventQuery) ([]Event, error)
	// Latest is each session's last hook event of the kinds asked for.
	Latest(ctx context.Context, q LatestQuery) (map[string]Latest, error)
	// LatestAt is each of a project's agents' last hook event of the kinds
	// asked for at or before a moment, by agent.
	LatestAt(ctx context.Context, q LatestAtQuery) (map[string]Latest, error)
	// Explain is a fact back to its machine, path and offset.
	Explain(ctx context.Context, ref Ref) (Trace, error)
	// Lag is how far the index is behind files.
	Lag(ctx context.Context, files []FileID) (Lag, error)
	// ForgeSpenders are the agents that called the forge's program most
	// since a moment, through skein's shim (#3586).
	ForgeSpenders(ctx context.Context, q ForgeQuery) ([]ForgeSpend, error)
}

// Read is the index's read side.
func (x *Index) Read() Reader { return reader{x} }

type reader struct{ x *Index }

// A Dim is what Usage groups by.
type Dim string

// The dimensions. Ticket, Kind and Tool are refused.
const (
	DimProject Dim = "project"
	DimAgent   Dim = "agent"
	DimSession Dim = "session"
	DimModel   Dim = "model"
	DimTicket  Dim = "ticket"
	DimKind    Dim = "kind"
	DimTool    Dim = "tool"
)

// ErrNotBuilt is a query the read side does not answer.
var ErrNotBuilt = errors.New("the index does not answer this")

// A UsageQuery asks for tokens and counts. A filter of "" is any.
type UsageQuery struct {
	Project, Agent, Session, Ticket, Model string
	From, To                               time.Time // To zero: no end
	// Bucket 0 is one row per group; else one per bucket, UTC-aligned. A
	// bucket's prompts and compactions come on the row with model "": a
	// consumer grouping by model folds that row into the bucket's total.
	Bucket    time.Duration
	By        []Dim
	Subagents bool // fold subagent sessions into their top-level parent
	// Files, when given, are the files the answer should cover: Covered
	// then says how far behind them the index is.
	Files []FileID
}

// A Usage is one group's tokens and counts.
type Usage struct {
	Project, Agent, Session, Model, Ticket, Kind, Tool string
	Bucket                                             time.Time
	In, Out, Thinking, CacheRead, Cache5m, Cache1h     int64
	Cost                                               *float64 // nil when any call in the group has no price
	Unpriced                                           int
	Calls, Actions, Errors, Prompts, Compactions       int
	MaxContext                                         int64
	LastAt                                             time.Time
}

// A UsageResult is the rows and what they cover: a partial index never
// answers a partial sum as a whole (unread is never 0).
type UsageResult struct {
	Rows    []Usage
	Covered Coverage
}

// Coverage is what an answer was read from: the sources the index holds,
// since and until when, and, when the query named its files, how many of
// them it is behind on or has never read.
type Coverage struct {
	Sources, Behind, Unindexed int
	BehindBytes                int64
	Oldest, Newest             time.Time
}

// A SessionQuery asks for sessions, newest first. A filter of "" is any.
type SessionQuery struct {
	Project, Agent string
	IDs            []string
	Since          time.Time
	Limit          int // 0 is 1000
}

// A Session is one session with its newest call's model and context.
type Session struct {
	ID, Machine, Kind, Parent, Project, Agent string
	StartedAt, EndedAt                        time.Time
	End                                       string
	LastCallAt                                time.Time
	Model                                     string
	Context                                   int64
}

// An ActionQuery asks for one session's tool calls in a window, newest first.
type ActionQuery struct {
	Session  string
	From, To time.Time
	Limit    int // 0 is 1000
}

// An Action is one tool call.
type Action struct {
	ID, Call, Session string
	At                time.Time
	Tool, MCPServer   string
	Target            string
	Async             bool
	OK                *bool
	EndedAt           time.Time
	ResultBytes       *int64
	Spawned           string
}

// An EventQuery asks for hook events in a window, newest first: one
// session's, or every session's when Session is "".
type EventQuery struct {
	Session  string
	From, To time.Time
	Limit    int // 0 is 1000
}

// An Event is one hook event.
type Event struct {
	Session, Project, Agent, Kind string
	Detail                        string // what the kind leaves open: an attention's why
	At                            time.Time
}

// A LatestQuery asks for each session's last hook event among Kinds, any
// kind when Kinds is empty, and whether one of After's kinds came later.
type LatestQuery struct {
	Sessions, Kinds, After []string
}

// A LatestAtQuery asks for each of Project's Agents' last hook event among
// Kinds, any kind when Kinds is empty, at or before At and from From on,
// and whether one of After's kinds came later in its session by At.
type LatestAtQuery struct {
	Project              string
	Agents, Kinds, After []string
	From, At             time.Time
}

// A Latest is a session's last event, as a LatestQuery asked.
type Latest struct {
	Event
	After bool // an event of the query's After kinds came after it
}

// A Ref names one fact: a table and its key.
type Ref struct{ Table, Key string }

// A Trace is where a fact was read: `tail -c +(Offset+1) Path | head -1`.
type Trace struct {
	Ref
	Machine, Path string
	Offset        int64
	GoneAt        time.Time // zero while the file is there
}

// Lag is how far the index is behind the files it was asked about: Behind
// of them it holds and has not read to their end, by BehindBytes;
// Unindexed it has never read, of UnindexedBytes. Gone are the live
// sources none of the files is, which Claude swept since the last Sweep.
// Sources and Gone count the sources of the kinds the files are, so the
// ledger is no transcript gone when doctor asks about the transcripts.
type Lag struct {
	Sources, Behind, Unindexed, Gone int
	BehindBytes, UnindexedBytes      int64
	LastRead                         time.Time
}

const defaultLimit = 1000

func limit(n int) int {
	if n <= 0 {
		return defaultLimit
	}
	return n
}

// window is from and to in Unix milliseconds, to unbounded when zero.
func window(from, to time.Time) (int64, int64) {
	t := int64(math.MaxInt64)
	if !to.IsZero() {
		t = ms(to)
	}
	f := int64(0)
	if !from.IsZero() {
		f = ms(from)
	}
	return f, t
}

func at(v int64) time.Time { return time.UnixMilli(v).UTC() }

func atOr(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return at(v.Int64)
}

// Resume is Reader.Resume.
func (r reader) Resume(ctx context.Context, id FileID) (Position, bool, error) {
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return Position{}, false, err
	}
	// the state and the rows it goes on from, at one snapshot
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Position{}, false, rd.count(err)
	}
	defer func() { _ = tx.Rollback() }()
	var p Position
	var hs []byte
	var format sql.NullInt64
	err = tx.QueryRowContext(ctx, stResume, sql.Named("machine", r.x.o.Machine), sql.Named("dev", int64(id.Dev)), sql.Named("ino", int64(id.Ino))). //nolint:gosec // SQLite's integers
																			Scan(&p.Source, &p.Offset, &p.HeadLen, &hs, &format, &p.State)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Position{}, false, nil
	case err != nil:
		return Position{}, false, rd.count(err)
	case !id.Matches(p.HeadLen, hs):
		return Position{}, false, nil // another file under the inode: Advance retires the row
	case p.Offset > id.Size:
		return Position{Source: p.Source, Offset: p.Offset, HeadLen: p.HeadLen}, false, nil
	}
	p.Format = int(format.Int64)
	if !format.Valid || p.Format != r.x.o.Format || p.State == nil {
		p.State = nil
		return p, false, nil
	}
	if kind(id) != Transcript {
		return p, true, nil // a Past is a transcript's rows; another source goes on from its state alone
	}
	if p.Past, err = past(ctx, tx, p.Source, r.x.o.Steps, r.x.o.Messages); err != nil {
		return Position{}, false, rd.count(err)
	}
	return p, true, nil
}

// Version is Reader.Version.
func (r reader) Version(ctx context.Context) (int64, error) {
	if err := r.x.ensure(ctx, false); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, r.x.readTimeout())
	defer cancel()
	r.x.mu.Lock()
	c := r.x.ver
	r.x.mu.Unlock()
	if c == nil {
		return 0, ErrLocked
	}
	// data_version is per connection: one connection reads it, or two reads
	// on two connections could agree by chance across a write.
	var v int64
	if err := c.QueryRowContext(ctx, stDataVersion).Scan(&v); err != nil {
		return 0, r.x.count(err)
	}
	return v, nil
}

// Usage is Reader.Usage.
func (r reader) Usage(ctx context.Context, q UsageQuery) (UsageResult, error) {
	if q.Ticket != "" {
		return UsageResult{}, fmt.Errorf("%w: usage by ticket", ErrNotBuilt)
	}
	for _, d := range q.By {
		if d == DimTicket || d == DimKind || d == DimTool {
			return UsageResult{}, fmt.Errorf("%w: usage by %s", ErrNotBuilt, d)
		}
	}
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return UsageResult{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return UsageResult{}, rd.count(err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := usage(ctx, tx, q)
	if err != nil {
		return UsageResult{}, rd.count(err)
	}
	if res.Covered, err = coverage(ctx, tx, r.x.o.Machine, q.Files); err != nil {
		return UsageResult{}, rd.count(err)
	}
	return res, nil
}

// A usage row's key: a session's bucket and model.
type ukey struct {
	session, model string
	bucket         int64
}

func usage(ctx context.Context, tx *sql.Tx, q UsageQuery) (UsageResult, error) {
	from, to := window(q.From, q.To)
	bucket := q.Bucket.Milliseconds()
	args := []any{sql.Named("bucket", bucket), sql.Named("from", from), sql.Named("to", to), sql.Named("project", q.Project),
		sql.Named("agent", q.Agent), sql.Named("session", q.Session), sql.Named("model", q.Model)}
	rows, err := tx.QueryContext(ctx, stUsage, args...)
	if err != nil {
		return UsageResult{}, err
	}
	byKey := map[ukey]*Usage{}
	var order []ukey
	for rows.Next() {
		var u Usage
		var b, last int64
		if err := rows.Scan(&u.Project, &u.Agent, &u.Session, &b, &u.Model, &u.In, &u.Out, &u.Thinking, &u.CacheRead, new(int64),
			&u.Prompts, &u.Calls, &u.Actions, &u.Errors, &u.Compactions, &u.MaxContext, &last); err != nil {
			_ = rows.Close()
			return UsageResult{}, err
		}
		u.Bucket, u.LastAt = at(b), at(last)
		k := ukey{u.Session, u.Model, b}
		byKey[k] = &u
		order = append(order, k)
	}
	if err := rows.Close(); err != nil {
		return UsageResult{}, err
	}
	cost := map[ukey]float64{}
	rows, err = tx.QueryContext(ctx, stUsageCalls, args...)
	if err != nil {
		return UsageResult{}, err
	}
	for rows.Next() {
		var k ukey
		var c5, c1, unpriced, last int64
		var c sql.NullFloat64
		if err := rows.Scan(&k.session, &k.bucket, &k.model, &c5, &c1, &c, &unpriced, &last); err != nil {
			_ = rows.Close()
			return UsageResult{}, err
		}
		if u := byKey[k]; u != nil {
			u.Cache5m, u.Cache1h, u.Unpriced = c5, c1, int(unpriced)
			if t := at(last); t.After(u.LastAt) {
				u.LastAt = t
			}
			cost[k] = c.Float64
		}
	}
	if err := rows.Close(); err != nil {
		return UsageResult{}, err
	}
	if q.Subagents {
		if err := fold(ctx, tx, byKey); err != nil {
			return UsageResult{}, err
		}
	}
	return UsageResult{Rows: group(order, byKey, cost, q.By, bucket != 0)}, nil
}

// fold moves each subagent session's rows onto its top-level session.
func fold(ctx context.Context, tx *sql.Tx, byKey map[ukey]*Usage) error {
	rows, err := tx.QueryContext(ctx, stRoots)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	type root struct{ id, project, agent string }
	roots := map[string]root{}
	for rows.Next() {
		var s string
		var r root
		if err := rows.Scan(&s, &r.id, &r.project, &r.agent); err != nil {
			return err
		}
		roots[s] = r
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, u := range byKey {
		if r, ok := roots[u.Session]; ok {
			u.Session, u.Project, u.Agent = r.id, r.project, r.agent
		}
	}
	return nil
}

// group sums the rows by the dimensions asked for, in the order first met.
func group(order []ukey, byKey map[ukey]*Usage, cost map[ukey]float64, by []Dim, bucketed bool) []Usage {
	has := map[Dim]bool{}
	for _, d := range by {
		has[d] = true
	}
	type gkey struct {
		project, agent, session, model string
		bucket                         time.Time
	}
	sums := map[gkey]*Usage{}
	costs := map[gkey]float64{}
	var out []gkey
	for _, k := range order {
		u := byKey[k]
		var g gkey
		if has[DimProject] {
			g.project = u.Project
		}
		if has[DimAgent] {
			g.agent = u.Agent
		}
		if has[DimSession] {
			g.session = u.Session
		}
		if has[DimModel] {
			g.model = u.Model
		}
		if bucketed {
			g.bucket = u.Bucket
		}
		s := sums[g]
		if s == nil {
			s = &Usage{Project: g.project, Agent: g.agent, Session: g.session, Model: g.model, Bucket: g.bucket}
			sums[g] = s
			out = append(out, g)
		}
		s.In += u.In
		s.Out += u.Out
		s.Thinking += u.Thinking
		s.CacheRead += u.CacheRead
		s.Cache5m += u.Cache5m
		s.Cache1h += u.Cache1h
		s.Unpriced += u.Unpriced
		s.Calls += u.Calls
		s.Actions += u.Actions
		s.Errors += u.Errors
		s.Prompts += u.Prompts
		s.Compactions += u.Compactions
		s.MaxContext = max(s.MaxContext, u.MaxContext)
		if u.LastAt.After(s.LastAt) {
			s.LastAt = u.LastAt
		}
		costs[g] += cost[k]
	}
	rows := make([]Usage, 0, len(out))
	for _, g := range out {
		s := sums[g]
		if s.Unpriced == 0 && s.Calls > 0 {
			c := costs[g]
			s.Cost = &c
		}
		rows = append(rows, *s)
	}
	return rows
}

// coverage is what the index holds, and, given files, how far behind them.
func coverage(ctx context.Context, tx *sql.Tx, machine string, files []FileID) (Coverage, error) {
	l, oldest, err := lag(ctx, tx, machine, files)
	if err != nil {
		return Coverage{}, err
	}
	return Coverage{Sources: l.Sources, Behind: l.Behind, Unindexed: l.Unindexed, BehindBytes: l.BehindBytes,
		Oldest: oldest, Newest: l.LastRead}, nil
}

// Lag is Reader.Lag.
func (r reader) Lag(ctx context.Context, files []FileID) (Lag, error) {
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return Lag{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Lag{}, rd.count(err)
	}
	defer func() { _ = tx.Rollback() }()
	l, _, err := lag(ctx, tx, r.x.o.Machine, files)
	return l, rd.count(err)
}

// lag is Lag, and when the oldest live source was first read.
func lag(ctx context.Context, tx *sql.Tx, machine string, files []FileID) (Lag, time.Time, error) {
	rows, err := tx.QueryContext(ctx, stSourcesLiveFirst, sql.Named("machine", machine))
	if err != nil {
		return Lag{}, time.Time{}, err
	}
	kinds := map[string]bool{}
	for _, f := range files {
		kinds[kind(f)] = true
	}
	held := map[fileKey]int64{}
	var l Lag
	var oldest time.Time
	for rows.Next() {
		var dev, ino, offset, first, last int64
		var k string
		if err := rows.Scan(&dev, &ino, &offset, &first, &last, &k); err != nil {
			_ = rows.Close()
			return Lag{}, time.Time{}, err
		}
		if len(files) > 0 && !kinds[k] {
			continue // a source of a kind not asked about
		}
		held[fileKey{uint64(dev), uint64(ino)}] = offset //nolint:gosec // stored from uint64
		if t := at(last); t.After(l.LastRead) {
			l.LastRead = t
		}
		if t := at(first); oldest.IsZero() || t.Before(oldest) {
			oldest = t
		}
	}
	if err := rows.Close(); err != nil {
		return Lag{}, time.Time{}, err
	}
	l.Sources = len(held)
	seen := map[fileKey]bool{}
	for _, f := range files {
		k := fileKey{f.Dev, f.Ino}
		if seen[k] {
			continue
		}
		seen[k] = true
		off, ok := held[k]
		switch {
		case !ok:
			l.Unindexed++
			l.UnindexedBytes += f.Size
		case f.Size > off:
			l.Behind++
			l.BehindBytes += f.Size - off
		}
	}
	if len(files) > 0 {
		for k := range held {
			if !seen[k] {
				l.Gone++
			}
		}
	}
	return l, oldest, nil
}

// Sessions is Reader.Sessions.
func (r reader) Sessions(ctx context.Context, q SessionQuery) ([]Session, error) {
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return nil, err
	}
	ids := q.IDs
	if ids == nil {
		ids = []string{}
	}
	j, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	since := int64(0)
	if !q.Since.IsZero() {
		since = ms(q.Since)
	}
	rows, err := db.QueryContext(ctx, stSessions, sql.Named("project", q.Project), sql.Named("agent", q.Agent),
		sql.Named("ids", string(j)), sql.Named("since", since), sql.Named("limit", limit(q.Limit)))
	if err != nil {
		return nil, rd.count(err)
	}
	defer func() { _ = rows.Close() }()
	var out []Session
	for rows.Next() {
		var s Session
		var started int64
		var ended, last, ctxSize sql.NullInt64
		if err := rows.Scan(&s.ID, &s.Machine, &s.Kind, &s.Parent, &s.Project, &s.Agent, &started, &ended, &s.End,
			&last, &s.Model, &ctxSize); err != nil {
			return nil, rd.count(err)
		}
		s.StartedAt, s.EndedAt, s.LastCallAt, s.Context = at(started), atOr(ended), atOr(last), ctxSize.Int64
		out = append(out, s)
	}
	return out, rd.count(rows.Err())
}

// Actions is Reader.Actions.
func (r reader) Actions(ctx context.Context, q ActionQuery) ([]Action, error) {
	if q.Session == "" {
		return nil, errors.New("index: actions are read one session at a time")
	}
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return nil, err
	}
	from, to := window(q.From, q.To)
	rows, err := db.QueryContext(ctx, stActions, sql.Named("session", q.Session), sql.Named("from", from), sql.Named("to", to),
		sql.Named("limit", limit(q.Limit)))
	if err != nil {
		return nil, rd.count(err)
	}
	defer func() { _ = rows.Close() }()
	var out []Action
	for rows.Next() {
		var a Action
		var t int64
		var ok sql.NullBool
		var ended, bytes sql.NullInt64
		if err := rows.Scan(&a.ID, &a.Call, &a.Session, &t, &a.Tool, &a.MCPServer, &a.Target, &a.Async, &ok, &ended, &bytes, &a.Spawned); err != nil {
			return nil, rd.count(err)
		}
		a.At, a.EndedAt = at(t), atOr(ended)
		if ok.Valid {
			a.OK = &ok.Bool
		}
		if bytes.Valid {
			a.ResultBytes = &bytes.Int64
		}
		out = append(out, a)
	}
	return out, rd.count(rows.Err())
}

// Events is Reader.Events.
func (r reader) Events(ctx context.Context, q EventQuery) ([]Event, error) {
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return nil, err
	}
	from, to := window(q.From, q.To)
	args := []any{sql.Named("from", from), sql.Named("to", to), sql.Named("limit", limit(q.Limit))}
	st := stEventsAll
	if q.Session != "" {
		st, args = stEventsOf, append(args, sql.Named("session", q.Session))
	}
	rows, err := db.QueryContext(ctx, st, args...)
	if err != nil {
		return nil, rd.count(err)
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var e Event
		var t int64
		if err := rows.Scan(&e.Session, &e.Project, &e.Agent, &e.Kind, &e.Detail, &t); err != nil {
			return nil, rd.count(err)
		}
		e.At = at(t)
		out = append(out, e)
	}
	return out, rd.count(rows.Err())
}

// A ForgeQuery asks for the agents of Project ("" is every project) that
// called the forge's program since Since, at most Limit of them (0 is the
// read's default).
type ForgeQuery struct {
	Project string
	Since   time.Time
	Limit   int
}

// A ForgeSpend is one agent's calls of the forge's program: those that
// reached its REST API and its GraphQL API, and how many of all wrote.
type ForgeSpend struct {
	Project, Agent       string
	REST, GraphQL, Write int
}

// Calls is every call s counts.
func (s ForgeSpend) Calls() int { return s.REST + s.GraphQL }

// ForgeSpenders is Reader.ForgeSpenders.
func (r reader) ForgeSpenders(ctx context.Context, q ForgeQuery) ([]ForgeSpend, error) {
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, stForgeSpenders, sql.Named("since", ms(q.Since)), sql.Named("project", q.Project),
		sql.Named("limit", limit(q.Limit)))
	if err != nil {
		return nil, rd.count(err)
	}
	var out []ForgeSpend
	for rows.Next() {
		var s ForgeSpend
		if err := rows.Scan(&s.Project, &s.Agent, &s.REST, &s.GraphQL, &s.Write); err != nil {
			return nil, rd.count(errors.Join(err, rows.Close()))
		}
		out = append(out, s)
	}
	return out, rd.count(errors.Join(rows.Err(), rows.Close()))
}

// Latest is Reader.Latest.
func (r reader) Latest(ctx context.Context, q LatestQuery) (map[string]Latest, error) {
	out := map[string]Latest{}
	if len(q.Sessions) == 0 {
		return out, nil
	}
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, 3)
	for name, v := range map[string][]string{"sessions": q.Sessions, "kinds": q.Kinds, "after": q.After} {
		j, err := json.Marshal(append([]string{}, v...)) // nil is [], never null
		if err != nil {
			return nil, err
		}
		args = append(args, sql.Named(name, string(j)))
	}
	rows, err := db.QueryContext(ctx, stLatest, args...)
	if err != nil {
		return nil, rd.count(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var l Latest
		var t int64
		if err := rows.Scan(&l.Session, &l.Kind, &l.Detail, &t, &l.After); err != nil {
			return nil, rd.count(err)
		}
		l.At = at(t)
		out[l.Session] = l
	}
	return out, rd.count(rows.Err())
}

// LatestAt is Reader.LatestAt.
func (r reader) LatestAt(ctx context.Context, q LatestAtQuery) (map[string]Latest, error) {
	out := map[string]Latest{}
	if len(q.Agents) == 0 || q.At.Before(q.From) {
		return out, nil
	}
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return nil, err
	}
	args := []any{sql.Named("project", q.Project), sql.Named("from", ms(q.From)), sql.Named("at", ms(q.At))}
	for name, v := range map[string][]string{"agents": q.Agents, "kinds": q.Kinds, "after": q.After} {
		j, err := json.Marshal(append([]string{}, v...)) // nil is [], never null
		if err != nil {
			return nil, err
		}
		args = append(args, sql.Named(name, string(j)))
	}
	rows, err := db.QueryContext(ctx, stLatestAt, args...)
	if err != nil {
		return nil, rd.count(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var l Latest
		var t int64
		if err := rows.Scan(&l.Agent, &l.Session, &l.Kind, &l.Detail, &t, &l.After); err != nil {
			return nil, rd.count(err)
		}
		l.At, l.Project = at(t), q.Project
		out[l.Agent] = l
	}
	return out, rd.count(rows.Err())
}

// explain are the statements Explain reads a fact's line with, by table.
var explain = map[string]string{"calls": stExplainCall, "actions": stExplainAction, "prompts": stExplainPrompt}

// Explain is Reader.Explain.
func (r reader) Explain(ctx context.Context, ref Ref) (Trace, error) {
	st, ok := explain[ref.Table]
	if !ok {
		return Trace{}, fmt.Errorf("%w: tracing a row of %s", ErrNotBuilt, ref.Table)
	}
	db, ctx, rd, err := r.x.reader(ctx)
	defer rd.close()
	if err != nil {
		return Trace{}, err
	}
	t := Trace{Ref: ref}
	var gone sql.NullInt64
	if err := db.QueryRowContext(ctx, st, sql.Named("key", ref.Key)).Scan(&t.Machine, &t.Path, &t.Offset, &gone); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Trace{}, fmt.Errorf("index: no %s %q", ref.Table, ref.Key)
		}
		return Trace{}, rd.count(err)
	}
	t.GoneAt = atOr(gone)
	return t, nil
}
