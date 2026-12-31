//go:build cgo

package store

// launches and instances, what a fleet's starts and runs keep of what they
// launched: the session each agent's next start resumes, and the throwaways
// a run made, for the share they count against. Written by the fleet's one
// writer, a row in place of the one of its key.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.LaunchRows = (*Writer)(nil)

// PutLaunch is spec.LaunchRows': l's row in place of its agent's. A launch
// with no fleet, agent, session or time is refused before the transaction.
func (w *Writer) PutLaunch(ctx context.Context, l spec.Launch) error {
	if l.Project == "" || l.Agent == "" || l.Session == "" || l.At.IsZero() {
		return fmt.Errorf("%w: a launch names its fleet, agent, session and when it launched: %+v", spec.ErrRefusedRow, l)
	}
	return w.queueTo(ctx, spec.MovedLaunches, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO launches (project, agent, session_id, "at") VALUES (?, ?, ?, ?)
			ON CONFLICT (project, agent) DO UPDATE SET session_id = excluded.session_id, "at" = excluded."at"`,
			l.Project, l.Agent, l.Session, l.At.UTC())
		if err != nil {
			return fmt.Errorf("keep %s's launch: %w", l.Agent, refusedRow(err))
		}
		return nil
	})
}

// launchRead is an agent's last launch, and launchesRead every agent's, read
// each time one of them moved.
//
//nolint:gochecknoglobals // statements' texts, hot (hot.go)
var (
	launchRead   = hot(`SELECT session_id, "at" FROM launches WHERE project = ? AND agent = ?`)
	launchesRead = hot(`SELECT agent, session_id, "at" FROM launches WHERE project = ? ORDER BY agent`)
)

// Launch is spec.LaunchRows', read from the database directly.
func (w *Writer) Launch(ctx context.Context, project, agent string) (spec.Launch, bool, error) {
	l := spec.Launch{Project: project, Agent: agent}
	err := w.s.db.QueryRowContext(ctx, launchRead, project, agent).Scan(&l.Session, &l.At)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return spec.Launch{}, false, nil
	case err != nil:
		return spec.Launch{}, false, fmt.Errorf("read %s's launch: %w", agent, err)
	}
	l.At = l.At.UTC()
	return l, true, nil
}

var _ spec.LaunchLister = (*Writer)(nil)

// Launches is spec.LaunchLister's: the last launch of every agent of project,
// in one query, ordered by agent.
func (w *Writer) Launches(ctx context.Context, project string) ([]spec.Launch, error) {
	rows, err := w.s.db.QueryContext(ctx, launchesRead, project)
	if err != nil {
		return nil, fmt.Errorf("list %s's launches: %w", project, err)
	}
	defer rows.Close() //nolint:errcheck // a read
	var out []spec.Launch
	for rows.Next() {
		l := spec.Launch{Project: project}
		if err := rows.Scan(&l.Agent, &l.Session, &l.At); err != nil {
			return nil, fmt.Errorf("list %s's launches: %w", project, err)
		}
		l.At = l.At.UTC()
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list %s's launches: %w", project, err)
	}
	return out, nil
}

// PutInstance is spec.LaunchRows': in's row in place of its name's. An
// instance with no fleet, name, kind or time is refused before the
// transaction.
func (w *Writer) PutInstance(ctx context.Context, in spec.Instance) error {
	if in.Project == "" || in.Name == "" || in.Kind == "" || in.At.IsZero() {
		return fmt.Errorf("%w: an instance names its fleet, name, kind and when it was run: %+v", spec.ErrRefusedRow, in)
	}
	return w.queueTo(ctx, "instances", func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO instances (project, name, kind, parent, team, task, "at") VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project, name) DO UPDATE SET kind = excluded.kind, parent = excluded.parent, team = excluded.team,
			task = excluded.task, "at" = excluded."at"`,
			in.Project, in.Name, in.Kind, in.Parent, null(in.Team), null(in.Task), in.At.UTC())
		if err != nil {
			return fmt.Errorf("keep the instance %s: %w", in.Name, refusedRow(err))
		}
		return nil
	})
}

// Instance is spec.LaunchRows', read from the database directly.
func (w *Writer) Instance(ctx context.Context, project, name string) (spec.Instance, bool, error) {
	in := spec.Instance{Project: project, Name: name}
	var team, task sql.NullString
	err := w.s.db.QueryRowContext(ctx, `SELECT kind, parent, team, task, "at" FROM instances WHERE project = ? AND name = ?`, project, name).
		Scan(&in.Kind, &in.Parent, &team, &task, &in.At)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return spec.Instance{}, false, nil
	case err != nil:
		return spec.Instance{}, false, fmt.Errorf("read the instance %s: %w", name, err)
	}
	in.Team, in.Task, in.At = team.String, task.String, in.At.UTC()
	return in, true, nil
}

var _ spec.InstanceLister = (*Writer)(nil)

// Instances is spec.InstanceLister's: every instance of project, in one
// query, ordered by name.
func (w *Writer) Instances(ctx context.Context, project string) ([]spec.Instance, error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT name, kind, parent, team, task, "at" FROM instances WHERE project = ? ORDER BY name`, project)
	if err != nil {
		return nil, fmt.Errorf("list %s's instances: %w", project, err)
	}
	defer rows.Close() //nolint:errcheck // a read
	var out []spec.Instance
	for rows.Next() {
		in := spec.Instance{Project: project}
		var team, task sql.NullString
		if err := rows.Scan(&in.Name, &in.Kind, &in.Parent, &team, &task, &in.At); err != nil {
			return nil, fmt.Errorf("list %s's instances: %w", project, err)
		}
		in.Team, in.Task, in.At = team.String, task.String, in.At.UTC()
		out = append(out, in)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list %s's instances: %w", project, err)
	}
	return out, nil
}
