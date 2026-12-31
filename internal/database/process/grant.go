package process

// Who may write: the program that holds the Engine's lock and is the
// installed skein-engine. It keeps mistakes out, not a program of this same
// user that sets out to get round it, which can say another's process id
// where the system names none.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/database/socket"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type grants struct {
	state     string
	machine   string
	installed func(ctx context.Context, pid int) (bool, error)
	say       func(format string, a ...any)

	mu    sync.Mutex
	known string            // the writer found to be the installed Engine
	given map[string]string // database to the writer it has a line for
}

// allow is the socket's Grant, whose line in the database's history is
// written once for each writer.
func (g *grants) allow(ctx context.Context, name string, db any, pid int) error {
	writer, err := g.writer(ctx, pid)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.given[name] == writer {
		return nil
	}
	if err := g.tell(ctx, name, db, writer); err != nil {
		return fmt.Errorf("the grant has no line in %s's history: %w", name, err)
	}
	g.given[name] = writer
	return nil
}

// writer names the process pid where it may write. The lock is looked at at
// every ask, and the program once for each holder of it.
func (g *grants) writer(ctx context.Context, pid int) (string, error) {
	path := filepath.Join(g.state, spec.EngineLockName)
	h, held, err := lock.Probe(path, path+".note")
	switch {
	case err != nil:
		return "", fmt.Errorf("the Engine's lock %s can't be read: %w", path, err)
	case !held:
		return "", fmt.Errorf("%w: no skein-engine holds its lock, so process %d is not it", socket.ErrNotWriter, pid)
	case h.By != pid:
		return "", fmt.Errorf("%w: process %d does not hold the Engine's lock, process %d does", socket.ErrNotWriter, pid, h.By)
	}
	writer := fmt.Sprintf("%d since %s", pid, h.Since.UTC().Format(time.RFC3339Nano))
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.known == writer {
		return writer, nil
	}
	ok, err := g.installed(ctx, pid)
	switch {
	case err != nil:
		return "", fmt.Errorf("which program process %d runs can't be read: %w", pid, err)
	case !ok:
		return "", fmt.Errorf("%w: process %d holds the Engine's lock and is not the installed %s", socket.ErrNotWriter, pid, spec.EngineProgram)
	}
	g.known = writer
	return writer, nil
}

// forget has the next write to the database name leave its line again: the
// one it left is not in a restored ledger.
func (g *grants) forget(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.given, name)
}

// tell adds the grant's line to the database's own ledger, before its first
// write. The machine's database holds no ledger, so its grant is a line of
// the program's log.
func (g *grants) tell(ctx context.Context, name string, db any, writer string) error {
	why := spec.EngineProgram + ", process " + writer + ", writes to this database"
	if name == spec.MachineDatabaseName {
		g.say("%s: %s", name, why)
		return nil
	}
	r, ok := db.(spec.LedgerRecorder)
	if !ok {
		return errors.New("this database keeps no ledger")
	}
	project := strings.TrimPrefix(name, "fleet-")
	b, err := json.Marshal(ledger.Line{Machine: g.machine, At: time.Now().UTC(), Project: project, Action: ledger.WriteGranted, By: spec.DatabaseProgram,
		Reason: why})
	if err != nil {
		return err
	}
	return r.RecordLine(ctx, project, b)
}
