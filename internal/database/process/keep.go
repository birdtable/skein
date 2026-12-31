package process

// The upkeep on a schedule. The Engine says which databases' settings rows
// are right (spec.DatabaseSettled), and it works on those alone.

import (
	"context"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Keep keeps the databases in shape on a schedule until ctx ends: it sweeps
// those in swept, which are the ones whose own settings are right, and backs
// up those in copied, every open one. Both are none while no Engine that said
// so is connected. It calls hold before each piece of work, which keeps the
// process until release. The process closes no database before it is back.
type Keep func(ctx context.Context, swept, copied spec.HeldDatabases, hold func() (release func()))

// keeping runs c.Keep beside what is served, until ctx ends.
func (c Config) keeping(ctx context.Context, all *databases, eng *engine) {
	if c.Keep == nil {
		return
	}
	ctx, done, err := all.order(ctx)
	if err != nil {
		return // the process ends
	}
	go func() {
		defer done()
		c.Keep(ctx, settled{all: all, engine: eng}, settled{all: all, engine: eng, any: true}, all.hold)
	}()
}

// settle takes the Engine's word that the settings of names are right, and
// says whether the machine's is one of them. A connection that closed since
// it was sent takes the word with it.
func (e *engine) settle(names []string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settled = nil
	if e.open == 0 || !slices.Contains(names, spec.MachineDatabaseName) {
		return false
	}
	e.settled = map[string]bool{}
	for _, name := range names {
		e.settled[name] = true
	}
	return true
}

// unsettle takes the word back once the machine's database, which holds the
// settings, is another: its rows are as old as the backup.
func (e *engine) unsettle() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settled = nil
}

// right is whether the settings of name are right by the Engine's last word.
func (e *engine) right(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.settled[name]
}

// settled are the open databases whose settings are right, and none while the
// machine's own are not: the settings are read there. With any, each open
// one, for the backup, which reads the machine's row alone.
type settled struct {
	all    *databases
	engine *engine
	any    bool
}

// Held is spec.HeldDatabases'.
func (s settled) Held() []spec.HeldDatabase {
	if !s.engine.right(spec.MachineDatabaseName) {
		return nil
	}
	return slices.DeleteFunc(s.all.held(), func(h spec.HeldDatabase) bool { return !s.any && !s.engine.right(h.Name) })
}

// WhileOpen is spec.HeldDatabases'. The process closes them after whoever is
// handed them, an order of the databases, and a restore waits for do; Held's
// may be closed by one, and then answer that they are. While a restore has or
// waits for the machine's, do gets none, but with any.
func (s settled) WhileOpen(do func([]spec.HeldDatabase)) {
	s.all.whileOpen(s.Held, func(open []spec.HeldDatabase) {
		if !s.any && !slices.ContainsFunc(open, func(h spec.HeldDatabase) bool { return h.Name == spec.MachineDatabaseName }) {
			open = nil
		}
		do(open)
	})
}

// allOpen are the open databases, whatever the Engine said of them.
type allOpen struct{ all *databases }

// Held is spec.HeldDatabases'.
func (a allOpen) Held() []spec.HeldDatabase { return a.all.held() }

// WhileOpen is spec.HeldDatabases', as settled's is.
func (a allOpen) WhileOpen(do func([]spec.HeldDatabase)) { a.all.whileOpen(a.Held, do) }

// held are the open databases, the machine's first and then each fleet's by
// name.
func (d *databases) held() []spec.HeldDatabase {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []spec.HeldDatabase
	for name, one := range d.all {
		if one.db != nil {
			out = append(out, spec.HeldDatabase{Name: name, Fleet: projectOf(name), DB: one.db})
		}
	}
	slices.SortFunc(out, func(a, b spec.HeldDatabase) int { return strings.Compare(a.Fleet, b.Fleet) })
	return out
}
