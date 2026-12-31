package edges

import (
	"cmp"
	"context"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapSessionLister is l, the session list of the runtime called runtime,
// with its List recorded through r: each list appends one
// skein.edge.runtime.<runtime>.session_list event. A list
// whose own list could not be read in some home (SessionListing.NoList),
// which holds every start, is recorded as failed and still returns the
// listing as it was. Its reason is unread, but for a list that was cut off,
// whose program may never have run: that one is a timeout or canceled, as any
// other call's is. l is registered
// among the adapters linked, as runtime/<runtime>/sessions, beside the
// runtime's own runtime/<runtime>. The wrapper holds no state of its own
// and changes no argument and no result.
//
// Program and EnvSettings, the runtime's spec.SetupEnv, which the same
// value carries, answer from skein's own values and are not recorded: they
// run nothing. Where l carries no SetupEnv they answer "" and nil.
func WrapSessionLister(r *Recorder, runtime string, l spec.SessionLister) (*SessionListerEdge, error) {
	if err := Register(Link{Adapter: "runtime/" + runtime + "/sessions", Direction: localExecAndFiles,
		Protocol: "process and file read", R9: "closed for starts while its list can't be read"}); err != nil {
		return nil, err
	}
	return &SessionListerEdge{r: r, l: l, runtime: runtime}, nil
}

// A SessionListerEdge is a session lister whose List is recorded.
type SessionListerEdge struct {
	r       *Recorder
	l       spec.SessionLister
	runtime string
}

var (
	_ spec.SessionLister = (*SessionListerEdge)(nil)
	_ spec.SetupEnv      = (*SessionListerEdge)(nil)
)

// noListError is a list the runtime could not read in a home, for the
// record only: the caller gets the listing itself.
type noListError struct {
	why  string
	errs []error
}

func (e noListError) Error() string { return "the session list is unread: " + e.why }

// Reason is the code the Recorder writes for it: unread, or how the list was
// cut off where every home not read was.
func (e noListError) Reason() string {
	cut := ""
	for _, err := range e.errs {
		if cut = reasonOf(err); cut != ReasonTimeout && cut != ReasonCanceled {
			return ReasonUnread
		}
	}
	return cmp.Or(cut, ReasonUnread)
}

// List records the runtime's session list of homes, its target the
// runtime's name.
func (w *SessionListerEdge) List(ctx context.Context, alive spec.Liveness, homes []spec.Home) spec.SessionListing {
	var out spec.SessionListing
	_ = w.r.Call("runtime", w.runtime+".session_list", w.runtime, func() (Sent, error) {
		out = w.l.List(ctx, alive, homes)
		if len(out.NoList) > 0 {
			return Sent{}, noListError{why: strings.Join(out.NoList, "; "), errs: out.NoListErrs}
		}
		return Sent{}, nil
	})
	return out
}

// Unwrap is the session lister underneath.
func (w *SessionListerEdge) Unwrap() spec.SessionLister { return w.l }

// Program is the runtime's own, not recorded.
func (w *SessionListerEdge) Program() string {
	if e, ok := w.l.(spec.SetupEnv); ok {
		return e.Program()
	}
	return ""
}

// EnvSettings are the runtime's own, not recorded.
func (w *SessionListerEdge) EnvSettings() []string {
	if e, ok := w.l.(spec.SetupEnv); ok {
		return e.EnvSettings()
	}
	return nil
}
