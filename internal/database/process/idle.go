package process

// A fleet's database unused for long is closed, and its next call opens it
// again, so memory follows the fleets in use.

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// idleClose is how long a fleet's database goes unused before it is closed,
// as the Engine's own does.
const idleClose = 10 * time.Minute

// closingIdle closes, until ctx ends, each fleet's database that no call or
// upkeep has used for idle. The machine's stays open.
func (c Config) closingIdle(ctx context.Context, all *databases) {
	idle := c.IdleClose
	if idle == 0 {
		idle = idleClose
	}
	ctx, done, err := all.order(ctx) // the process closes no database until it is back
	if err != nil {
		return
	}
	go func() {
		defer done()
		tick := time.NewTicker(min(idle/10, time.Minute))
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				for _, name := range all.unused(idle) {
					switch closed, err := all.shut(name, idle); {
					case err != nil:
						c.say("%s's database, unused for %s, did not close: %v", name, idle, err)
					case closed:
						c.say("%s's database is closed, unused for %s; its next call opens it again", name, idle)
					}
				}
			}
		}
	}()
}

func (c Config) say(format string, a ...any) {
	if c.Say != nil {
		c.Say(format, a...)
	}
}

// unused are the open fleet databases last used idle or more ago, by name.
func (d *databases) unused(idle time.Duration) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for name, one := range d.all {
		if name != spec.MachineDatabaseName && one.db != nil && time.Since(one.used) >= idle {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// shut closes name where nobody uses it now or has since idle ago, and says
// whether it did.
func (d *databases) shut(name string, idle time.Duration) (bool, error) {
	g := d.gate(name)
	if !g.upkeep.TryAcquire(everyone) {
		return false, nil
	}
	defer g.upkeep.Release(everyone)
	if !g.asks.TryAcquire(everyone) {
		return false, nil
	}
	defer g.asks.Release(everyone)
	if !g.writes.TryAcquire(everyone) {
		return false, nil
	}
	defer g.writes.Release(everyone)
	d.mu.Lock()
	one := d.all[name]
	if one == nil || one.db == nil || time.Since(one.used) < idle {
		d.mu.Unlock()
		return false, nil
	}
	db := one.db
	one.db, one.idle, one.shut = nil, true, nil // its next call opens it again, or says why not
	d.mu.Unlock()
	return true, d.closed(name, db)
}

// closed closes db, name's, and tells unclosed where that never returned.
func (d *databases) closed(name string, db io.Closer) error {
	err := db.Close()
	if errors.Is(err, spec.ErrNotClosed) {
		d.unclosed(name, err)
	}
	return err
}

// touch notes that name is used now.
func (d *databases) touch(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if one := d.all[name]; one != nil {
		one.used = time.Now()
	}
}
