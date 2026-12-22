package inbox

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// countedStore is a Memory whose reads are counted: one agent's (one) and
// the fleet's list (all), the list failing with fail where it is set.
type countedStore struct {
	*Memory
	one, all atomic.Int64
	fail     error
}

func (c *countedStore) Held(d paths.Dirs, project, agent string, past int) ([]Note, int, error) {
	c.one.Add(1)
	return c.Memory.Held(d, project, agent, past)
}

func (c *countedStore) HeldAll(d paths.Dirs, project string) (map[string][]Marked, error) {
	c.all.Add(1)
	if c.fail != nil {
		return nil, c.fail
	}
	return c.Memory.HeldAll(d, project)
}

// Within a read begun with ReadOnce, every agent's held notes come from
// one list of the fleet's: read once for all of them, read again after a
// note is posted, unread for every agent where the list could not be read,
// each agent alone where the Store cannot list them, and each agent alone
// again once the read ends.
//
// What it costs when this fails: a read of the fleet asks the Engine three
// or four times an agent, or a note posted during a read is not seen by the
// rest of it, or a list that failed reads as an empty inbox.
func TestAReadOfAFleetReadsItsInboxesInOneList(t *testing.T) { //nolint:paralleltest // serial: it wires the package's Store
	d := paths.Dirs{State: isolate.TempDir(t)}
	agents := []string{"builder-1", "builder-2", "hub"}
	c := &countedStore{Memory: NewMemory()}
	Use(c)
	t.Cleanup(func() { Use(NewMemory()) })
	for i, a := range agents {
		if err := Post(t.Context(), d, "acme", a, Note{ID: fmt.Sprintf("n-%d", i), At: time.Now(), From: "hub", Text: "the next ticket"}); err != nil {
			t.Fatal(err)
		}
	}
	readAll := func() {
		t.Helper()
		for _, a := range agents {
			if n, err := Pending(d, "acme", a); err != nil || n != 1 {
				t.Errorf("%s: %d pending, %v, want 1", a, n, err)
			}
			if notes, _, err := Held(d, "acme", a); err != nil || len(notes) != 1 {
				t.Errorf("%s: %d held, %v, want 1", a, len(notes), err)
			}
		}
	}

	end := ReadOnce(d, "acme")
	readAll()
	if one, all := c.one.Load(), c.all.Load(); one != 0 || all != 1 {
		t.Errorf("a read of %d agents: %d agents' reads and %d lists, want none and 1", len(agents), one, all)
	}
	if err := Post(t.Context(), d, "acme", "hub", Note{ID: "n-late", At: time.Now(), From: "builder-1", Text: "done"}); err != nil {
		t.Fatal(err)
	}
	if n, err := Pending(d, "acme", "hub"); err != nil || n != 2 || c.all.Load() != 2 {
		t.Errorf("after a post in the read: hub has %d pending, %v, after %d lists; want 2 after 2", n, err, c.all.Load())
	}
	if err := Drop(t.Context(), d, "acme", "hub", spec.LetGo{IDs: []string{"n-late"}, At: time.Now(), Why: "withdrawn"}); err != nil {
		t.Fatal(err)
	}
	end()

	c.one.Store(0)
	readAll()
	if one := c.one.Load(); one != int64(2*len(agents)) {
		t.Errorf("after the read: %d agents' reads, want each agent's read alone, %d", one, 2*len(agents))
	}

	c.fail = errors.New("skein-engine did not answer")
	end = ReadOnce(d, "acme")
	for _, a := range agents {
		if notes, _, err := Held(d, "acme", a); err == nil {
			t.Errorf("%s: %d held where the list failed, want unread", a, len(notes))
		}
	}
	end()

	c.fail = ErrNoList
	c.one.Store(0)
	c.all.Store(0)
	end = ReadOnce(d, "acme")
	readAll()
	end()
	if one, all := c.one.Load(), c.all.Load(); one != int64(2*len(agents)) || all != 1 {
		t.Errorf("a Store that cannot list: %d agents' reads and %d lists, want each agent alone (%d) after one try", one, all, 2*len(agents))
	}
}
