//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// AddNotice is spec.Notices', on notices: n is added in one transaction of the
// one writer, or refused with a *spec.NoticeTaken where a row has its key. Its
// line and failure are redacted before they are written.
func (w *Writer) AddNotice(ctx context.Context, n spec.Notice) error {
	if err := noticeKey(n); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		held, err := noticesOf(ctx, tx, n.Project, `ask = ? AND step = ? AND channel = ? AND recipient = ?`, n.Ask, n.Step, n.Channel, n.To)
		if err != nil {
			return err
		}
		if len(held) > 0 {
			return &spec.NoticeTaken{Held: held[0]}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO notices (project, ask, step, channel, recipient, kind, agent, line,
			state, due_at, sent_at, closed_at, created_at, attempts, last_error, tried_at, failing_since)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			n.Project, n.Ask, n.Step, n.Channel, n.To, n.Kind, n.Agent, redacted(n.Text),
			n.State, n.Due.UTC(), nullTime(n.Sent), nullTime(n.Closed), n.Created.UTC(), n.Attempts, nullText(redacted(n.Err)),
			nullTime(n.Tried), nullTime(n.Failing))
		if err != nil {
			return fmt.Errorf("add %s's notice: %w", n.Ask, err)
		}
		return nil
	})
}

// PutNotice is spec.Notices': n's state, times, attempts and failure written
// over the row with its key, the failure redacted; a row that is not there
// is refused.
func (w *Writer) PutNotice(ctx context.Context, n spec.Notice) error {
	if err := noticeKey(n); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE notices SET state = ?, due_at = ?, sent_at = ?, closed_at = ?,
			attempts = ?, last_error = ?, tried_at = ?, failing_since = ?
			WHERE project = ? AND ask = ? AND step = ? AND channel = ? AND recipient = ?`,
			n.State, n.Due.UTC(), nullTime(n.Sent), nullTime(n.Closed), n.Attempts, nullText(redacted(n.Err)),
			nullTime(n.Tried), nullTime(n.Failing),
			n.Project, n.Ask, n.Step, n.Channel, n.To)
		if err != nil {
			return fmt.Errorf("put %s's notice: %w", n.Ask, err)
		}
		if k, err := res.RowsAffected(); err != nil || k == 0 {
			return errors.Join(fmt.Errorf("no notice for %s step %d to %s on %s", n.Ask, n.Step, n.To, n.Channel), err)
		}
		return nil
	})
}

// OpenNotices is spec.Notices', read from the database directly: project's rows
// that are not closed, by ask, step, channel and recipient.
func (w *Writer) OpenNotices(ctx context.Context, project string) ([]spec.Notice, error) {
	return noticesOf(ctx, w.s.db, project, `state <> 'closed'`)
}

// noticesOf is project's rows that where picks, by ask, step, channel and
// recipient.
func noticesOf(ctx context.Context, q rowsDB, project, where string, args ...any) (out []spec.Notice, err error) {
	rows, err := q.QueryContext(ctx, `SELECT ask, step, channel, recipient, kind, agent, line, state,
		due_at, sent_at, closed_at, created_at, attempts, last_error, tried_at, failing_since FROM notices
		WHERE project = ? AND `+where+` ORDER BY ask, step, channel, recipient`, append([]any{project}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("read %s's notices: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		n := spec.Notice{Project: project}
		var sent, closed, tried, failing sql.NullTime
		var last sql.NullString
		if err := rows.Scan(&n.Ask, &n.Step, &n.Channel, &n.To, &n.Kind, &n.Agent, &n.Text, &n.State,
			&n.Due, &sent, &closed, &n.Created, &n.Attempts, &last, &tried, &failing); err != nil {
			return nil, fmt.Errorf("read %s's notices: %w", project, err)
		}
		n.Due, n.Created = n.Due.UTC(), n.Created.UTC()
		if sent.Valid {
			n.Sent = sent.Time.UTC()
		}
		if closed.Valid {
			n.Closed = closed.Time.UTC()
		}
		if tried.Valid {
			n.Tried = tried.Time.UTC()
		}
		if failing.Valid {
			n.Failing = failing.Time.UTC()
		}
		n.Err = last.String
		out = append(out, n)
	}
	return out, rows.Err()
}

// noticeKey is what is missing from n's key.
func noticeKey(n spec.Notice) error {
	if n.Project == "" || n.Ask == "" || n.Step < 0 || n.Channel == "" || n.To == "" {
		return fmt.Errorf("a notice names a project, an ask, a step from 0, a channel and a recipient: %+v", n)
	}
	return nil
}

// redacted is s with what must not be kept taken out, by skein's rules.
func redacted(s string) string { return redact.Shapes().String(s) }

// nullText is s, NULL where it is empty.
func nullText(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
