package spec

import (
	"context"
	"errors"
)

// ErrNoRoute is what a Notifier returns when no route is configured: the
// channel is off by default, and nothing is sent until a person
// names one.
var ErrNoRoute = errors.New("no notification route is configured")

// A Notifier tells the operator what only the fleet knows.
// The adapter is the one place that opens a connection; the
// watch and the doctor name only this. Answers never return through the
// channel: a person's button runs a skein command under their identity, so
// the guards hold.
type Notifier interface {
	// Name is the adapter's, such as ntfy.
	Name() string
	// Send delivers note to route, with buttons where the adapter can
	// show them (ntfy takes none). An empty channel is ErrNoRoute.
	Send(ctx context.Context, route Route, note Note, buttons []Button) (Delivery, error)
	// Routes are what the adapter can address: a topic, a chat, a person.
	Routes() []Route
}

// A Note is one push: a title, a line of body, how urgent, and tags.
type Note struct {
	Title    string
	Body     string
	Priority int // 1 to 5; 0 for the adapter's default
	Tags     []string
}

// A Route is where a Note goes. The zero Route is the configured default.
type Route struct {
	Kind string // a topic, a chat, a person
	Addr string
}

// A Button is an action offered with a Note: its label and the skein
// command it runs, under the person's identity.
type Button struct {
	Label   string
	Command string
}

// A Delivery is what a Notifier hands back for a Send: the route it went
// to and the adapter's own id for it, "" where it has none.
type Delivery struct {
	Route Route
	ID    string
}

// Channels is a build's operator channel registry: the
// Notifier a machine's configured address names, nil for none, which is off
// and no adapter, and the warning for a machine that names none.
// cmd/skein's wire() fills Channel from adapters/notify; the core reads only
// this (P12).
type Channels struct {
	For     func(addr string) Notifier
	Missing func(addr string) string
}

// Channel is the build's own.
var Channel Channels

// Notifier is the channel addr names, nil when it names none or nothing is
// wired.
func (c Channels) Notifier(addr string) Notifier {
	if c.For == nil {
		return nil
	}
	return c.For(addr)
}

// Warning is what to tell a person whose machine names no channel, "" for
// one that names one.
func (c Channels) Warning(addr string) string {
	if c.Missing == nil {
		return ""
	}
	return c.Missing(addr)
}
