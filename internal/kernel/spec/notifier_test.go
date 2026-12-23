package spec

import (
	"context"
	"errors"
	"testing"
)

type fakeNotifier struct{ routes []Route }

func (f fakeNotifier) Name() string { return "fake" }

func (f fakeNotifier) Send(_ context.Context, r Route, _ Note, _ []Button) (Delivery, error) {
	if len(f.routes) == 0 {
		return Delivery{}, ErrNoRoute
	}
	if r == (Route{}) {
		r = f.routes[0]
	}
	return Delivery{Route: r, ID: "1"}, nil
}

func (f fakeNotifier) Routes() []Route { return f.routes }

var _ Notifier = fakeNotifier{}

// Send takes a route and buttons; the zero route is the default, and a
// channel with no route is ErrNoRoute.
func TestNotifierSendSignature(t *testing.T) {
	ctx := context.Background()
	var n Notifier = fakeNotifier{}
	if _, err := n.Send(ctx, Route{}, Note{Body: "stalled"}, nil); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("empty channel: err = %v, want ErrNoRoute", err)
	}
	n = fakeNotifier{routes: []Route{{Kind: "topic", Addr: "acme"}}}
	rc, err := n.Send(ctx, Route{}, Note{Title: "builder-2"}, []Button{{Label: "park", Command: "skein agent pause builder-2"}})
	if err != nil || rc.Route.Addr != "acme" {
		t.Fatalf("Send = %+v, %v", rc, err)
	}
}
