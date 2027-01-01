package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// Readers that ask for the same rows while they are read wait for that read,
// each for as long as its own context lets it. One that asks once a commit
// has moved the table reads for itself, and so does each where the read
// failed.
//
// What it costs when this fails: at each commit every reader that asks at once
// has skein-database read the same rows again, one reader's cut-off ask fails
// another's, or a command that reads back its own write is told of the rows
// before it.
func TestReadersThatAskAtOnceShareOneRead(t *testing.T) {
	t.Parallel()
	cut := errors.New("cut off")
	for _, c := range []struct {
		what  string
		moved bool  // a commit moves the table before the second reader asks
		fails error // what the first read comes to
		given bool  // whether the second reader has given up
		loads int32
		want  string // the second reader's
		err   error
	}{
		{what: "a read under way", loads: 1, want: "1"},
		{what: "a table moved since it began", moved: true, loads: 2, want: "2"},
		{what: "a read that failed", fails: cut, loads: 2, want: "2"},
		{what: "a reader that gave up", given: true, loads: 1, err: context.Canceled},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var h heldRows[string]
				var loads atomic.Int32
				end := make(chan struct{})
				load := func() ([]string, error) {
					n := loads.Add(1)
					if n == 1 {
						<-end
						if c.fails != nil {
							return nil, c.fails
						}
					}
					return []string{fmt.Sprint(n)}, nil
				}
				var first, second []string
				var firstErr, secondErr error
				go func() { first, firstErr = h.read(t.Context(), "acme", load) }()
				synctest.Wait()
				if c.moved {
					h.drop()
				}
				ctx, giveUp := context.WithCancel(t.Context())
				defer giveUp()
				go func() { second, secondErr = h.read(ctx, "acme", load) }()
				synctest.Wait()
				if c.given {
					giveUp()
					synctest.Wait()
				}
				close(end)
				synctest.Wait()
				if !errors.Is(firstErr, c.fails) || c.fails == nil && !slices.Equal(first, []string{"1"}) {
					t.Errorf("the first reader: %v, %v", first, firstErr)
				}
				if !errors.Is(secondErr, c.err) || c.err == nil && !slices.Equal(second, []string{c.want}) {
					t.Errorf("the second reader: %v, %v, want %s, %v", second, secondErr, c.want, c.err)
				}
				if n := loads.Load(); n != c.loads {
					t.Errorf("read %d times, want %d", n, c.loads)
				}
				if c.moved { // what the later read found stays held, not the earlier one's
					if held, _, _ := h.held("acme"); !slices.Equal(held, []string{"2"}) {
						t.Errorf("held %v, want the read begun after the move", held)
					}
				}
			})
		})
	}
}
