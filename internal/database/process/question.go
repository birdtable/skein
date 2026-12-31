package process

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/database/queries"
	"github.com/birdtable/skein/internal/database/socket"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// asked is what the shared questions read: the machine's database, and each
// fleet's as a question comes to it.
func (c Config) asked(all *databases) socket.Asked {
	return func(ctx context.Context) (queries.Databases, error) {
		machine, err := rowsOf[queries.MachineRows](ctx, all, spec.MachineDatabaseName)
		if err != nil {
			return queries.Databases{}, fmt.Errorf("this computer's database: %w", err)
		}
		return queries.Databases{
			Machine: machine, Host: c.Machine, Now: time.Now,
			Fleet: func(ctx context.Context, name string) (queries.FleetRows, error) {
				return rowsOf[queries.FleetRows](ctx, all, "fleet-"+name)
			},
		}, nil
	}
}

// rowsOf is the database name, open, as the questions read it.
func rowsOf[T any](ctx context.Context, all *databases, name string) (T, error) {
	var none T
	db, err := all.use(ctx, name)
	if err != nil {
		return none, err
	}
	rows, ok := db.(T)
	if !ok {
		return none, fmt.Errorf("%s answers no shared question", name)
	}
	return rows, nil
}
