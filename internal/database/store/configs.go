//go:build cgo

package store

// configs, each config an agent's start kept and the one it was last
// started with: written by the fleet's one writer, and moved with an
// agent's rename.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.ConfigRows = (*Writer)(nil)

// PutConfig is spec.ConfigRows': c's row in place of one of its agent,
// kind and key, and where c is Started its agent's start row in place of
// the last, in one transaction. A config with no fleet, agent, kind, key,
// body or time, a version marked started, or a flag that is not one name is
// refused before the transaction.
func (w *Writer) PutConfig(ctx context.Context, c spec.ConfigRow) error {
	if c.Project == "" || c.Agent == "" || c.Key == "" || len(c.Body) == 0 || c.At.IsZero() || (c.Kind != spec.ConfigEffective && c.Kind != spec.ConfigVersion) {
		return fmt.Errorf("%w: a config names its fleet, agent, kind, key, body and when it was kept: %s %s %q %q", spec.ErrRefusedRow, c.Project, c.Agent, c.Kind, c.Key)
	}
	if c.Started && c.Kind != spec.ConfigEffective {
		return fmt.Errorf("%w: an agent is started with an effective config, never a version", spec.ErrRefusedRow)
	}
	for _, f := range c.Flags {
		if f == "" || strings.ContainsAny(f, " \t\n") {
			return fmt.Errorf("%w: %q is not one flag's name", spec.ErrRefusedRow, f)
		}
	}
	if !json.Valid(c.Body) {
		return fmt.Errorf("%w: %s's config %s is not JSON", spec.ErrRefusedRow, c.Agent, c.Key)
	}
	return w.queueTo(ctx, spec.MovedConfigs, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_configs (project, agent, kind, key, body, "at") VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (project, agent, kind, key) DO UPDATE SET body = excluded.body, "at" = excluded."at"`,
			c.Project, c.Agent, c.Kind, c.Key, string(c.Body), c.At.UTC()); err != nil {
			return fmt.Errorf("keep %s's config %s: %w", c.Agent, c.Key, refusedRow(err))
		}
		if !c.Started {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO config_starts (project, agent, key, flags, "at") VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project, agent) DO UPDATE SET key = excluded.key, flags = excluded.flags, "at" = excluded."at"`,
			c.Project, c.Agent, c.Key, null(strings.Join(c.Flags, " ")), c.At.UTC()); err != nil {
			return fmt.Errorf("keep the config %s started with: %w", c.Agent, refusedRow(err))
		}
		return nil
	})
}

// Config is spec.ConfigRows', read from the database directly:
// spec.ErrNoConfig where there is none.
func (w *Writer) Config(ctx context.Context, project, agent, kind, key string) (spec.ConfigRow, error) {
	c := spec.ConfigRow{Project: project, Agent: agent, Kind: kind, Key: key}
	var body string
	err := w.s.db.QueryRowContext(ctx, `SELECT CAST(body AS VARCHAR), "at" FROM agent_configs WHERE project = ? AND agent = ? AND kind = ? AND key = ?`,
		project, agent, kind, key).Scan(&body, &c.At)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return spec.ConfigRow{}, spec.ErrNoConfig
	case err != nil:
		return spec.ConfigRow{}, fmt.Errorf("read %s's config %s: %w", agent, key, err)
	}
	c.Body, c.At = json.RawMessage(body), c.At.UTC()
	return c, nil
}

// StartedConfig is spec.ConfigRows': the effective config agent was last
// started with, and the flags' names, spec.ErrNoConfig where no start kept
// one. A start whose config is not kept is unread, never none.
func (w *Writer) StartedConfig(ctx context.Context, project, agent string) (spec.ConfigRow, error) {
	var key string
	var flags sql.NullString
	err := w.s.db.QueryRowContext(ctx, `SELECT key, flags FROM config_starts WHERE project = ? AND agent = ?`, project, agent).Scan(&key, &flags)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return spec.ConfigRow{}, spec.ErrNoConfig
	case err != nil:
		return spec.ConfigRow{}, fmt.Errorf("read the config %s started with: %w", agent, err)
	}
	c, err := w.Config(ctx, project, agent, spec.ConfigEffective, key)
	if errors.Is(err, spec.ErrNoConfig) {
		return spec.ConfigRow{}, fmt.Errorf("%s was started with config %s, which is not kept", agent, key)
	}
	if err != nil {
		return spec.ConfigRow{}, err
	}
	c.Started = true
	if flags.String != "" {
		c.Flags = strings.Fields(flags.String)
	}
	return c, nil
}

var _ spec.StartedConfigLister = (*Writer)(nil)

// startedRead is every agent's last start with the config it started with,
// null where that config is not kept.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var startedRead = hot(`SELECT s.agent, s.key, s.flags, CAST(c.body AS VARCHAR), c."at" FROM config_starts s
	LEFT JOIN agent_configs c ON c.project = s.project AND c.agent = s.agent AND c.kind = ? AND c.key = s.key
	WHERE s.project = ? ORDER BY s.agent`)

// StartedConfigs is spec.StartedConfigLister's: the config every agent of
// project was last started with, in one query, ordered by agent.
func (w *Writer) StartedConfigs(ctx context.Context, project string) ([]spec.ConfigRow, error) {
	rows, err := w.s.db.QueryContext(ctx, startedRead, spec.ConfigEffective, project)
	if err != nil {
		return nil, fmt.Errorf("list the configs %s started with: %w", project, err)
	}
	defer rows.Close() //nolint:errcheck // a read
	var out []spec.ConfigRow
	for rows.Next() {
		c := spec.ConfigRow{Project: project, Kind: spec.ConfigEffective, Started: true}
		var flags, body sql.NullString
		var at sql.NullTime
		if err := rows.Scan(&c.Agent, &c.Key, &flags, &body, &at); err != nil {
			return nil, fmt.Errorf("list the configs %s started with: %w", project, err)
		}
		if body.Valid && at.Valid {
			c.Body, c.At = json.RawMessage(body.String), at.Time.UTC()
		}
		if flags.String != "" {
			c.Flags = strings.Fields(flags.String)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list the configs %s started with: %w", project, err)
	}
	return out, nil
}

// MoveConfigs is spec.ConfigRows': every config of from and its start row
// become to's, in one transaction. A from with none is nothing to do; a to
// with one is refused with a *spec.ConfigsTaken, and nothing moves.
func (w *Writer) MoveConfigs(ctx context.Context, project, from, to string) error {
	if project == "" || from == "" || to == "" {
		return fmt.Errorf("%w: a config's move names its fleet and both agents", spec.ErrRefusedRow)
	}
	return w.queueTo(ctx, spec.MovedConfigs, func(ctx context.Context, tx *sql.Tx) error {
		held := spec.ConfigRow{Project: project, Agent: to}
		switch err := tx.QueryRowContext(ctx, `SELECT kind, key, "at", started FROM (
			SELECT ? AS kind, key, "at", true AS started FROM config_starts WHERE project = ? AND agent = ?
			UNION ALL SELECT kind, key, "at", false FROM agent_configs WHERE project = ? AND agent = ?)
			QUALIFY row_number() OVER (ORDER BY "at" DESC, started DESC, kind, key) <= 1`,
			spec.ConfigEffective, project, to, project, to).Scan(&held.Kind, &held.Key, &held.At, &held.Started); {
		case err == nil:
			held.At = held.At.UTC()
			return &spec.ConfigsTaken{Held: held}
		case !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("read %s's configs: %w", to, err)
		}
		for _, move := range []string{
			`UPDATE agent_configs SET agent = ? WHERE project = ? AND agent = ?`,
			`UPDATE config_starts SET agent = ? WHERE project = ? AND agent = ?`,
		} {
			if _, err := tx.ExecContext(ctx, move, to, project, from); err != nil {
				return fmt.Errorf("move %s's configs to %s: %w", from, to, refusedRow(err))
			}
		}
		return nil
	})
}
