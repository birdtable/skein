// Package databaseclient asks skein-database what the Engine asks its store:
// one method a message, named as the port's. It knows the messages and
// nothing of the database.
package databaseclient

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Send carries one message to a database and brings its answer back. An
// error is a database that was not reached, so the message may be sent again.
type Send func(context.Context, spec.DatabaseMessage) (spec.DatabaseAnswer, error)

// A Client asks one database, a fleet's or the machine's.
type Client struct {
	send   Send
	run    string
	number atomic.Uint64
}

// New is a client of the database send reaches, for the writer's run run.
func New(send Send, run string) *Client { return &Client{send: send, run: run} }

// ask sends name with args and reads its results into results.
func (c *Client) ask(ctx context.Context, name string, args []any, results ...any) error {
	m := spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: name, Run: c.run, Number: c.number.Add(1)}
	for _, arg := range args {
		raw, err := spec.WriteDatabaseValue(arg)
		if err != nil {
			return fmt.Errorf("%s: an argument can't be written: %w", name, err)
		}
		m.Args = append(m.Args, raw)
	}
	a, err := c.send(ctx, m)
	if err != nil {
		return fmt.Errorf("the database was not reached for %s: %w", name, err)
	}
	if len(a.Results) != len(results) && a.Refused == nil {
		return fmt.Errorf("%s: %d results answered, %d wanted", name, len(a.Results), len(results))
	}
	for i, into := range results {
		if i >= len(a.Results) {
			break
		}
		if err := spec.ReadDatabaseValue(a.Results[i], into); err != nil {
			return fmt.Errorf("%s: the answer can't be read: %w", name, err)
		}
	}
	if a.Refused != nil {
		return a.Refused
	}
	return nil
}

// one is ask for a method with one result.
func one[T any](ctx context.Context, c *Client, name string, args ...any) (T, error) {
	var v T
	err := c.ask(ctx, name, args, &v)
	return v, err
}

// found is ask for a method that also says whether there was one.
func found[T any](ctx context.Context, c *Client, name string, args ...any) (T, bool, error) {
	var (
		v  T
		ok bool
	)
	err := c.ask(ctx, name, args, &v, &ok)
	return v, ok, err
}

// write is ask for a method that answers its error alone.
func (c *Client) write(ctx context.Context, name string, args ...any) error {
	return c.ask(ctx, name, args)
}
