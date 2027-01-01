package process

// A database replaced by a restore while the process runs: whoever uses it is
// let finish, it is closed, its file replaced and opened again.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"golang.org/x/sync/semaphore"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// everyone is every share of a gate: whoever holds them all is alone.
const everyone = 1 << 30

// A gate is who uses one database: the upkeep ordered or scheduled of it, the
// calls that ask and the ones that write. A restore takes their shares in that
// order, so a long backup keeps only the restore waiting, and a long question
// the restore and the questions after it, never a write.
type gate struct{ upkeep, asks, writes *semaphore.Weighted }

func newGate() gate {
	return gate{upkeep: semaphore.NewWeighted(everyone), asks: semaphore.NewWeighted(everyone), writes: semaphore.NewWeighted(everyone)}
}

// gate is name's.
func (d *databases) gate(name string) gate {
	d.mu.Lock()
	defer d.mu.Unlock()
	g, ok := d.gates[name]
	if !ok {
		g = newGate()
		d.gates[name] = g
	}
	return g
}

// ordered is the database name as one order of upkeep has it:
// spec.OrderedDatabase.
type ordered struct {
	all  *databases
	name string
	gate gate
	held int64 // the upkeep's shares it holds
}

// Open is spec.OrderedDatabase's. No restore closes the database until done.
func (o *ordered) Open(ctx context.Context) (io.Closer, error) {
	if o.held == 0 {
		if err := o.gate.upkeep.Acquire(ctx, 1); err != nil {
			return nil, err
		}
		o.held = 1
	}
	return o.all.database(ctx, o.name)
}

// Replace is spec.OrderedDatabase's.
func (o *ordered) Replace(ctx context.Context, do func(context.Context) (bool, error)) error {
	if o.held != 0 {
		return errors.New("an order that opened its database can't replace it")
	}
	if err := o.gate.upkeep.Acquire(ctx, everyone); err != nil {
		return err
	}
	o.held = everyone
	if err := o.gate.asks.Acquire(ctx, everyone); err != nil {
		return err
	}
	defer o.gate.asks.Release(everyone)
	if err := o.gate.writes.Acquire(ctx, everyone); err != nil {
		return err
	}
	defer o.gate.writes.Release(everyone)
	return o.all.replace(ctx, o.name, do)
}

// done lets the database go.
func (o *ordered) done() { o.gate.upkeep.Release(o.held) }

// replace closes name where it is open, has do replace its file, and opens it
// again whatever came of it, on the process's own context: whoever asked may
// have gone. Its caller holds every share of name's gate, so no open of it
// begins meanwhile.
func (d *databases) replace(ctx context.Context, name string, do func(context.Context) (bool, error)) error {
	db, err := d.takeOut(ctx, name)
	if err != nil {
		return err
	}
	if db != nil {
		err = d.closed(name, db)
	}
	replaced := false
	if err != nil {
		err = fmt.Errorf("%s did not close, so nothing is restored: %w", name, err)
	} else if replaced, err = do(ctx); replaced {
		d.replaced(name) // before anyone has the new one
	}
	oerr := d.open(d.ctx, name) //nolint:contextcheck // the process's own: whoever asked may have gone, and the database is opened again all the same
	if replaced {
		d.moved(projectOf(name), []spec.Moved{{What: spec.MovedReplaced}})
	}
	if oerr == nil || d.ctx.Err() != nil || (err != nil && errors.Is(oerr, ErrNoDatabase)) {
		return err
	}
	return errors.Join(err, fmt.Errorf("%s does not open: %w", name, oerr))
}

// takeOut is name's open database, which nobody is handed from then on, and
// nil where it is not open. An open under way ends first.
func (d *databases) takeOut(ctx context.Context, name string) (io.Closer, error) {
	d.mu.Lock()
	one := d.all[name]
	d.mu.Unlock()
	if one == nil {
		return nil, nil //nolint:nilnil // nobody asked for it yet, which is no failure
	}
	select {
	case <-one.opened:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	db := one.db
	one.db, one.shut = nil, nil
	return db, nil
}

// used are the databases one call uses, by name, each let go once the call
// has been answered.
type used map[string]func()

type usedKey struct{}

// writesKey marks the context of a call that writes.
type writesKey struct{}

// toWrite has next's calls use their databases as ones that write.
func toWrite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), writesKey{}, true)))
	})
}

// letGo has next's calls let go of the databases they used.
func letGo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := used{}
		defer func() {
			for _, free := range u {
				free()
			}
		}()
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), usedKey{}, u)))
	})
}

// use is name, open, which no restore closes until ctx's call is answered.
func (d *databases) use(ctx context.Context, name string) (io.Closer, error) {
	if err := d.keep(ctx, name); err != nil {
		return nil, err
	}
	return d.database(ctx, name)
}

// keep has no restore close name until ctx's call is answered.
func (d *databases) keep(ctx context.Context, name string) error {
	u, ok := ctx.Value(usedKey{}).(used)
	if !ok {
		return errors.New("a call uses a database that nothing lets go of")
	}
	if u[name] == nil { // a second share would wait for a restore that waits for the first
		mine := d.gate(name).asks
		if ctx.Value(writesKey{}) != nil {
			mine = d.gate(name).writes
		}
		if err := mine.Acquire(ctx, 1); err != nil {
			return err
		}
		u[name] = func() {
			d.touch(name)
			mine.Release(1)
		}
	}
	return nil
}

// whileOpen hands do those of held that no restore has or waits for, and none
// closes until do is back.
func (d *databases) whileOpen(held func() []spec.HeldDatabase, do func([]spec.HeldDatabase)) {
	mine := map[string]bool{}
	for _, h := range held() {
		if up := d.gate(h.Name).upkeep; up.TryAcquire(1) {
			defer up.Release(1)
			mine[h.Name] = true
		}
	}
	var out []spec.HeldDatabase
	for _, h := range held() { // again: one may have been replaced before it was held
		if mine[h.Name] {
			out = append(out, h)
		}
	}
	do(out)
}
