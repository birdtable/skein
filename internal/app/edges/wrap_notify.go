package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// NotifyAdapter is the adapter and src name of every notify edge:
// skein.edge.notify.send.
const NotifyAdapter = "notify"

// WrapNotify is n with every Send going through rec: one edge event per
// call, a failed one with its reason code, and Notifier's results returned
// as they came. It links notify, so skein doctor --edges lists it though
// nothing is sent. An empty channel makes no call: a Send
// to no route, with no route configured, goes through unrecorded, so the
// edges show none. The wrapper holds no state of its own.
func WrapNotify(n spec.Notifier, rec *Recorder) (spec.Notifier, error) {
	err := Register(Link{Adapter: NotifyAdapter, Direction: "out, network or local",
		Protocol: "HTTPS to a push service, SMTP, the OS notification API",
		R9:       "open: a failed notice is recorded with its failure; the decision still waits"})
	if err != nil {
		return nil, err
	}
	return notifier{Notifier: n, rec: rec}, nil
}

type notifier struct {
	spec.Notifier
	rec *Recorder
}

// Send is the adapter's, recorded as skein.edge.notify.send. Its target is
// the route's address, redacted by the Recorder to a host. It is an act of
// ctx's step: a step that was left sends no one a notice.
func (w notifier) Send(ctx context.Context, route spec.Route, note spec.Note, buttons []spec.Button) (spec.Delivery, error) {
	if !w.configured(route) {
		return w.Notifier.Send(ctx, route, note, buttons)
	}
	var d spec.Delivery
	target := route.Addr
	if target == "" {
		target = w.firstAddr()
	}
	err := act(ctx, func(fn func() (Sent, error)) error { return w.rec.Call(NotifyAdapter, "send", target, fn) }, func(ctx context.Context) (Sent, error) {
		var err error
		d, err = w.Notifier.Send(ctx, route, note, buttons)
		out := int64(len(note.Body))
		return Sent{Out: &out}, err
	})
	return d, err
}

// configured is whether a Send to route can reach anything: the route
// names an address, or the adapter lists one.
func (w notifier) configured(route spec.Route) bool {
	return route.Addr != "" || w.firstAddr() != ""
}

func (w notifier) firstAddr() string {
	for _, r := range w.Routes() {
		if r.Addr != "" {
			return r.Addr
		}
	}
	return ""
}
