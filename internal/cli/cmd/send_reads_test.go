package cmd

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// countedInbox is an inbox whose reads of held notes are counted by agent.
type countedInbox struct {
	inbox.Store
	mu    sync.Mutex
	reads map[string]int
}

func (c *countedInbox) Held(d paths.Dirs, project, agent string, past int) ([]inbox.Note, int, error) {
	c.mu.Lock()
	c.reads[agent]++
	c.mu.Unlock()
	return c.Store.Held(d, project, agent, past)
}

// counts is how many times each agent's held notes were read, and starts
// the count again.
func (c *countedInbox) counts() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	got := maps.Clone(c.reads)
	clear(c.reads)
	return got
}

// A send reads the held notes of the seat it sends to, and no other seat's:
// one read to sweep and count them, one more where a start carries them as
// its first prompt, and a running seat's delivery takes its count from the
// held call. The seats it does not send to are the Engine's worker's to read.
//
// What it costs when this fails: every send reads every seat's inbox a few
// times over, about 120 reads of the Engine's door for one note on a fleet
// of 40, and a lead's batch of sends is thousands a minute.
func TestASendReadsOnlyItsSeatsHeldNotes(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the inbox, deliveredWithin and ticketState, the package's own
	p := landed(t)
	counted := &countedInbox{Store: inbox.NewMemory(), reads: map[string]int{}}
	inbox.Use(counted)
	t.Cleanup(func() { inbox.Use(inbox.NewMemory()) })

	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder-1", Text: "take the next"}) })
	if code != 0 || !strings.Contains(out, "posted to builder-1's inbox") {
		t.Fatalf("the send to builder-1: exit %d\n%s", code, out)
	}
	got := counted.counts()
	for _, other := range []string{"hub", "builder-2", "builder-3"} {
		if got[other] != 0 {
			t.Errorf("a send to builder-1 read %s's held notes %d times, want none: %v", other, got[other], got)
		}
	}
	if n := got["builder-1"]; n == 0 || n > 2 {
		t.Errorf("a send that starts builder-1 read its held notes %d times, want one to count them and one for its start's prompt: %v", n, got)
	}
}

// failingInbox is an inbox whose reads of held notes fail as a database at
// its memory bound fails them, until let is set.
type failingInbox struct {
	inbox.Store
	mu  sync.Mutex
	let bool
}

func (f *failingInbox) Held(d paths.Dirs, project, agent string, past int) ([]inbox.Note, int, error) {
	f.mu.Lock()
	let := f.let
	f.mu.Unlock()
	if !let {
		return nil, 0, fmt.Errorf("%w of 96 MiB: machine.toml's [store] memory raises a fleet's", spec.ErrDatabaseAtBound)
	}
	return f.Store.Held(d, project, agent, past)
}

// A send whose note is posted wakes the agent for it when the count of what
// else is held fails, a database at its memory bound among the causes, and
// says why it counted none: the note is in the inbox, and a read that
// failed never keeps it from the agent.
//
// What it costs when this fails: a fleet whose database fills its bound
// posts every note and wakes no agent for any, and the leads start each
// agent by hand.
func TestASendWakesForItsNoteWhenTheHeldCountFails(t *testing.T) { //nolint:paralleltest // serial: it swaps the inbox, the package's own
	p := landed(t)
	failing := &failingInbox{Store: inbox.NewMemory()}
	inbox.Use(failing)
	t.Cleanup(func() { inbox.Use(inbox.NewMemory()) })

	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder-1", Text: "take the next"}) })
	if code != 0 || !strings.Contains(out, "posted to builder-1's inbox") {
		t.Fatalf("the send to builder-1: exit %d\n%s", code, out)
	}
	for _, want := range []string{"could not count what else is held for builder-1", "memory bound", "[store] memory"} {
		if !strings.Contains(out, want) {
			t.Errorf("the send does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "could not read builder-1's inbox") {
		t.Errorf("the send ended on the failed count:\n%s", out)
	}
}
