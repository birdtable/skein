package databaseclient_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A write to a program that ended is made again once Up has one run,
// upkeep is made once, after Up, and a look at the program's health has none
// started. A program Up can't have is no answer, and says why.
//
// What it costs when this fails: a write ends with the program that ended, a
// restore is made twice, doctor starts what it was asked to look at, or a
// queue takes a program that will not start for a refusal and drops the write.
func TestUpHasTheProgramRunAgainForACall(t *testing.T) {
	t.Parallel()
	const ended, done = "", "200 {}"
	write := func(p *databaseclient.Program) error {
		_, err := p.To(spec.MachineDatabaseName)(t.Context(), spec.DatabaseMessage{Name: "PutProject"})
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
	}{
		"a write":                        {call: write, answers: []string{ended, done}, ups: 1, ask: 2},
		"a write to one that answers":    {call: write, answers: []string{done}, ask: 1},
		"a write twice unanswered":       {call: write, answers: []string{ended}, ups: 1, ask: 2, down: true},
		"a write, and none can be had":   {call: write, answers: []string{ended}, up: wont, ups: 1, ask: 1, down: true},
		"upkeep":                         {call: restore, answers: []string{ended}, ups: 1, ask: 1, down: true},
		"upkeep, and none can be had":    {call: restore, answers: []string{done}, up: wont, ups: 1, down: true},
		"a look at the program's health": {call: health, answers: []string{ended}, ask: 1, down: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, asked := answering(t, c.answers...)
			ups := 0
			p.Up = func(context.Context) error { ups++; return c.up }
			err := c.call(p)
			if errors.Is(err, databaseclient.ErrNoAnswer) != c.down || (err != nil) != c.down {
				t.Errorf("it ended on %v, want no answer: %v", err, c.down)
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
