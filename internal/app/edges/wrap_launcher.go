package edges

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapLauncher is l with every call it makes outside skein recorded
// through r: a start, a resume, a close, a close of a settled session, a
// send, a list, a list of the sessions skein did not start and a state
// read each append one skein.edge.launcher.<name>.<op> event, a failed one
// with its reason code. l is registered among the
// adapters linked, as launcher/<its name>. The wrapper holds no state of its own and
// changes no argument and no result: what l returns is what it returns.
// Name and Capabilities answer from skein's own values, and Open only
// builds a command; none of the three is recorded.
//
// spec.Launcher's methods are wrapped, and the two roles that call outside
// skein on every round, spec.AllLister (the machine cap's list) and
// spec.DeadCloser, which spec.RoleOf hands a caller only where the
// launcher underneath has them. A caller that asks for another optional
// role (spec.WorkspaceProvider and the others) asks Unwrap's, unrecorded.
func WrapLauncher(r *Recorder, l spec.Launcher) (spec.Launcher, error) {
	link := Link{Adapter: "launcher/" + l.Name(), Direction: "out, local exec", Protocol: "process",
		R9: "closed for close: only what is settled (R3); open for list"}
	if l.Capabilities().Remote {
		link.Direction, link.Protocol = "out, network", "the launcher's remote API"
	}
	if err := Register(link); err != nil {
		return nil, err
	}
	return &launcherEdge{r: r, l: l, name: l.Name()}, nil
}

// launcherEdge is a launcher whose calls are recorded.
type launcherEdge struct {
	r    *Recorder
	l    spec.Launcher
	name string
}

// call records fn as the launcher's op on target.
func (w *launcherEdge) call(op, target string, fn func() (Sent, error)) error {
	return w.r.Call("launcher", w.name+"."+op, target, fn)
}

// act is call for an op that starts, closes or types, refused once ctx's
// step may act no more.
func (w *launcherEdge) act(ctx context.Context, op, target string, fn func(context.Context) (Sent, error)) error {
	return act(ctx, func(fn func() (Sent, error)) error { return w.call(op, target, fn) }, fn)
}

// Unwrap is the launcher underneath, for an optional role the wrapper does
// not carry.
func (w *launcherEdge) Unwrap() spec.Launcher { return w.l }

// Name is the launcher's own, not recorded.
func (w *launcherEdge) Name() string { return w.l.Name() }

// Capabilities are the launcher's own, not recorded.
func (w *launcherEdge) Capabilities() spec.LauncherCaps { return w.l.Capabilities() }

// Open is the launcher's command that attaches to h, not recorded: it
// only builds a command a person runs, and calls nothing outside skein.
func (w *launcherEdge) Open(h spec.Handle) (spec.Command, bool) { return w.l.Open(h) }

// Start records the launcher's start, its target the project.
func (w *launcherEdge) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	var h spec.Handle
	err := w.act(ctx, "start", project, func(ctx context.Context) (Sent, error) {
		var err error
		h, err = w.l.Start(ctx, project, agent, c)
		return Sent{}, err
	})
	return h, err
}

// Resume records the launcher's resume, its target the session's key.
func (w *launcherEdge) Resume(ctx context.Context, h spec.Handle, c spec.Command) (spec.Handle, error) {
	var out spec.Handle
	err := w.act(ctx, "resume", h.Key, func(ctx context.Context) (Sent, error) {
		var err error
		out, err = w.l.Resume(ctx, h, c)
		return Sent{}, err
	})
	return out, err
}

// Close records the launcher's close, its target the session's key.
func (w *launcherEdge) Close(ctx context.Context, h spec.Handle, grace time.Duration) error {
	return w.act(ctx, "close", h.Key, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.l.Close(ctx, h, grace)
	})
}

// CloseSettled records the launcher's close of a settled session, its
// target the session's key. A session not settled is the launcher's
// ErrNotSettled, recorded as a failed call, and nothing is closed.
func (w *launcherEdge) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	return w.act(ctx, "close_settled", h.Key, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.l.CloseSettled(ctx, h, grace, s)
	})
}

// Send records the launcher's send and the bytes of text sent.
func (w *launcherEdge) Send(ctx context.Context, h spec.Handle, text string) error {
	n := int64(len(text))
	return w.act(ctx, "send", h.Key, func(ctx context.Context) (Sent, error) {
		return Sent{Out: &n}, w.l.Send(ctx, h, text)
	})
}

// List records the launcher's list, its target the project.
func (w *launcherEdge) List(ctx context.Context, project string) ([]spec.Handle, error) {
	var hs []spec.Handle
	err := w.call("list", project, func() (Sent, error) {
		var err error
		hs, err = w.l.List(ctx, project)
		return Sent{}, err
	})
	return hs, err
}

// Outside records the launcher's list of the sessions skein did not
// start, its target the project.
func (w *launcherEdge) Outside(ctx context.Context, project string) ([]spec.Outside, error) {
	var outs []spec.Outside
	err := w.call("outside", project, func() (Sent, error) {
		var err error
		outs, err = w.l.Outside(ctx, project)
		return Sent{}, err
	})
	return outs, err
}

// State records the launcher's state read, its target the session's key.
func (w *launcherEdge) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	var (
		hold spec.Holding
		now  spec.Handle
	)
	err := w.call("state", h.Key, func() (Sent, error) {
		var err error
		hold, now, err = w.l.State(ctx, h)
		return Sent{}, err
	})
	return hold, now, err
}

// ListAll records the launcher's list of every project's sessions, for
// the machine cap. A caller reaches it through spec.RoleOf only
// where the launcher underneath can list them; asked of one that cannot,
// it is the words the callers print for that, spec.ErrNotSupported,
// recorded as a failed call.
func (w *launcherEdge) ListAll(ctx context.Context) ([]spec.Labelled, error) {
	var all []spec.Labelled
	err := w.call("list_all", "", func() (Sent, error) {
		al, ok := spec.RoleOf[spec.AllLister](w.l)
		if !ok {
			return Sent{}, cannotListAll(w.name)
		}
		var err error
		all, err = al.ListAll(ctx)
		return Sent{}, err
	})
	return all, err
}

// CloseDead records the launcher's close of a pane whose process has
// ended, its target the session's key. Asked of a launcher with no such
// pane, it is spec.ErrNotSupported, recorded as a failed call, and
// nothing is closed.
func (w *launcherEdge) CloseDead(ctx context.Context, h spec.Handle) error {
	return w.act(ctx, "close_dead", h.Key, func(ctx context.Context) (Sent, error) {
		d, ok := spec.RoleOf[spec.DeadCloser](w.l)
		if !ok {
			return Sent{}, spec.ErrNotSupported
		}
		return Sent{}, d.CloseDead(ctx, h)
	})
}

// notAllLister is a launcher that cannot list other projects' sessions,
// in the words mux.go and the machine cap print for one.
type notAllLister struct{ name string }

func cannotListAll(name string) error { return notAllLister{name: name} }

func (e notAllLister) Error() string {
	return "the " + e.name + " launcher cannot list other projects' sessions"
}

func (notAllLister) Unwrap() error { return spec.ErrNotSupported }
