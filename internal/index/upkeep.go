package index

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

// Upkeep's period, and how long the hooks' events are kept.
const (
	UpkeepEvery = time.Hour
	EventsKeep  = 7 * 24 * time.Hour
	batch       = 5000
)

// upkeep keeps the index bounded on its own, at most once an hour across
// every process, after a round's commit and under its flock.
// It runs inside the round's deadline: what it doesn't finish, the next
// process's round goes on with, since upkeep_at is written only at its end.
func (x *Index) upkeep(ctx context.Context) {
	now := x.now()
	x.mu.Lock()
	db, due := x.w, now.Sub(x.upkept) >= UpkeepEvery
	if due {
		x.upkept = now
	}
	x.mu.Unlock()
	if !due || db == nil {
		return
	}
	var last string
	err := db.QueryRowContext(ctx, stMetaGet, sql.Named("key", metaUpkeepAt)).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		_ = x.count(err)
		return
	}
	if v, perr := strconv.ParseInt(last, 10, 64); perr == nil && now.Sub(at(v)) < UpkeepEvery {
		return
	}
	if err := x.prune(ctx, db, now); err != nil {
		_ = x.count(err)
		return
	}
	x.retire(now)
	// wal_checkpoint(TRUNCATE) fails harmlessly while a reader holds the log,
	// and waits for none (rule 11)
	for _, s := range []string{"PRAGMA incremental_vacuum", "PRAGMA optimize", "PRAGMA busy_timeout = 0",
		"PRAGMA wal_checkpoint(TRUNCATE)", "PRAGMA busy_timeout = 250"} {
		if _, err := db.ExecContext(ctx, s); err != nil {
			_ = x.count(err)
		}
	}
	if _, err := db.ExecContext(ctx, stMetaSet, sql.Named("key", metaUpkeepAt), sql.Named("value", strconv.FormatInt(ms(now), 10))); err != nil {
		_ = x.count(err)
	}
	x.rewarm(ctx)
}

// rewarm has the read pool's idle connections parse the schema again
// after upkeep: PRAGMA optimize's ANALYZE changes the schema, and every
// connection parses it whole at its next statement, which cost the first
// read after a fresh index's first round 60 ms under the race detector
// and ran it out of its deadline under load. It is done
// here, at most once an hour and under the round's own bound, never a
// read's: a warm cut off by a read's deadline leaves its connection to be
// opened again by the next read. A read that holds a connection meanwhile
// parses the schema itself.
func (x *Index) rewarm(ctx context.Context) {
	x.mu.Lock()
	r := x.r
	x.mu.Unlock()
	if r == nil {
		return
	}
	if err := warm(ctx, r, x.o.Pool); err != nil {
		_ = x.count(err)
		return
	}
	x.mu.Lock()
	x.warmed += x.o.Pool
	x.mu.Unlock()
}

// prune deletes what retention lets go, a batch to a transaction: events
// and forge calls past EventsKeep, the detail rows of sessions idle past KeepDays (their
// sessions, minutes and totals stay for ever), and the checkpoints of
// swept sources.
func (x *Index) prune(ctx context.Context, db *sql.DB, now time.Time) error {
	for _, st := range []string{stEventsExpire, stForgeCallsExpire} {
		if err := drain(ctx, db, st, sql.Named("cut", ms(now.Add(-EventsKeep)))); err != nil {
			return err
		}
	}
	cut := ms(now.AddDate(0, 0, -x.o.KeepDays))
	for {
		ids, err := oldSessions(ctx, db, cut)
		if err != nil || len(ids) == 0 {
			if err == nil {
				err = drain(ctx, db, stDropSwept)
			}
			return err
		}
		for _, s := range ids {
			// prompts first lose the actions that delivered them, or deleting
			// those actions fails the prompts' deferred key at the commit
			for _, st := range []string{stUnlinkPrompts, stDropCalls, stDropPrompts, stDropFailures, stDropCompactions, stDropReceived, stDropBackgrounds} {
				if err := drain(ctx, db, st, sql.Named("s", s)); err != nil {
					return err
				}
			}
		}
	}
}

// drain runs a batched statement in its own transactions until a batch
// changes fewer rows than a full one.
func drain(ctx context.Context, db *sql.DB, st string, args ...any) error {
	for {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, st, args...)
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n < batch {
			return err
		}
	}
}

func oldSessions(ctx context.Context, db *sql.DB, cut int64) ([]string, error) {
	rows, err := db.QueryContext(ctx, stOldSessions, sql.Named("cut", cut))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		ids = append(ids, s)
	}
	return ids, rows.Err()
}
