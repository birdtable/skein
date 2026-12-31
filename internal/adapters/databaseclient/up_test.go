package databaseclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A write to a program that ended is made again once Up has one run,
// upkeep is made once, after Up, and a look at the program's health has none
// started. A program Up can't have is no answer, and says why. One that takes
// this process for no writer is another release's: Up has this one's run, and
// one that says so again is believed.
//
// What it costs when this fails: a write ends with the program that ended, a
// restore is made twice, doctor starts what it was asked to look at, or a
// queue takes a program that will not start for a refusal and drops the write,
// or an upgrade leaves an Engine whose every write is refused for good.
func TestUpHasTheProgramRunAgainForACall(t *testing.T) {
	t.Parallel()
	const ended, done, foreign = "", "200 {}", `200 {"Refused":{"Kind":"not_writer","Text":"not the installed one"}}`
	write := func(p *databaseclient.Program) error {
		a, err := p.To(spec.MachineDatabaseName)(t.Context(), spec.DatabaseMessage{Name: "PutProject"})
		if err == nil && a.Refused != nil {
			return a.Refused
		}
		return err
	}
	restore := func(p *databaseclient.Program) error {
		_, err := p.To(spec.MachineDatabaseName)(t.Context(), spec.DatabaseMessage{Name: "Restore"})
		return err
	}
	health := func(p *databaseclient.Program) error {
		_, err := p.Health(t.Context())
		return err
	}
	wont := errors.New("the disk is full")
	for name, c := range map[string]struct {
		call     func(*databaseclient.Program) error
		answers  []string
		up       error
		ups, ask int
		down     bool
		refused  bool
	}{
		"a write":                                       {call: write, answers: []string{ended, done}, ups: 1, ask: 2},
		"a write to one that answers":                   {call: write, answers: []string{done}, ask: 1},
		"a write twice unanswered":                      {call: write, answers: []string{ended}, ups: 1, ask: 2, down: true},
		"a write, and none can be had":                  {call: write, answers: []string{ended}, up: wont, ups: 1, ask: 1, down: true},
		"upkeep":                                        {call: restore, answers: []string{ended}, ups: 1, ask: 1, down: true},
		"upkeep, and none can be had":                   {call: restore, answers: []string{done}, up: wont, ups: 1, down: true},
		"a write to another release's":                  {call: write, answers: []string{foreign, done}, ups: 1, ask: 2},
		"a write refused twice":                         {call: write, answers: []string{foreign}, ups: 1, ask: 2, refused: true},
		"another release's, and none of its own is had": {call: write, answers: []string{foreign}, up: wont, ups: 1, ask: 1, down: true},
		"a look at the program's health":                {call: health, answers: []string{ended}, ask: 1, down: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, asked := answering(t, c.answers...)
			ups := 0
			p.Up = func(context.Context) error { ups++; return c.up }
			err := c.call(p)
			if errors.Is(err, databaseclient.ErrNoAnswer) != c.down || (err != nil) != (c.down || c.refused) {
				t.Errorf("it ended on %v, want no answer: %v, a refusal: %v", err, c.down, c.refused)
			}
			if c.refused && !errors.Is(err, spec.ErrNotWriter) {
				t.Errorf("it ended on %v, want %v", err, spec.ErrNotWriter)
			}
			if c.up != nil && (err == nil || !strings.Contains(err.Error(), c.up.Error())) {
				t.Errorf("it ended on %v, which does not say why: %v", err, c.up)
			}
			if ups != c.ups || len(asked()) != c.ask {
				t.Errorf("Up was called %d times and the program asked %d times, want %d and %d", ups, len(asked()), c.ups, c.ask)
			}
		})
	}
}

// A write the program takes and never answers is sent again within seconds,
// not after the minute an open may take.
//
// What it costs when this fails: a program that hangs once has every guarded
// tool call refused for a minute, since each gives up long before the write
// is tried again.
func TestAWriteThatHangsIsSoonSentAgain(t *testing.T) {
	t.Parallel()
	var asked, ups atomic.Int32
	p := serving(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // read whole, so that its context ends when the client leaves
		if asked.Add(1) == 1 {
			<-r.Context().Done()
			return
		}
		_, _ = io.WriteString(w, "{}") // a client that left is not this test's
	})
	p.Up = func(context.Context) error { ups.Add(1); return nil }
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second) // under an open's minute, over any load
	defer cancel()
	if _, err := p.To(spec.MachineDatabaseName)(ctx, spec.DatabaseMessage{Name: "PutProject"}); err != nil {
		t.Fatalf("the write ended on %v, want it sent again and answered", err)
	}
	if asked.Load() != 2 || ups.Load() != 1 {
		t.Errorf("it was sent %d times with %d looks at the program, want 2 and 1", asked.Load(), ups.Load())
	}
}
