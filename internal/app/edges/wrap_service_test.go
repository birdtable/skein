package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubService answers each service manager call with err, reads a running job, and
// records each call; what asks the service manager nothing answers fixed values.
type stubService struct {
	err   error
	asked *[]string
}

func (stubService) Label(project string) string  { return "dev.skein." + project }
func (stubService) Manager() spec.ServiceManager { return spec.ManagerLaunchd }
func (stubService) Ways() spec.ServiceWays       { return spec.ServiceWays{} }
func (stubService) EngineLabel() string          { return "dev.skein.engine" }

func (s stubService) Install(_ context.Context, u spec.ServiceUnit) error {
	*s.asked = append(*s.asked, "install "+u.Label+" "+u.Skein)
	return s.err
}

func (s stubService) Move(_ context.Context, u spec.ServiceUnit) (bool, error) {
	*s.asked = append(*s.asked, "move "+u.Label+" "+u.Skein)
	return s.err == nil, s.err
}

func (s stubService) Remove(_ context.Context, label string) error {
	*s.asked = append(*s.asked, "remove "+label)
	return s.err
}

func (s stubService) Enable(_ context.Context, u spec.ServiceUnit) error {
	*s.asked = append(*s.asked, "enable "+u.Label)
	return s.err
}

func (s stubService) Disable(_ context.Context, label string) error {
	*s.asked = append(*s.asked, "disable "+label)
	return s.err
}

func (s stubService) Restart(_ context.Context, label string) error {
	*s.asked = append(*s.asked, "restart "+label)
	return s.err
}

func (s stubService) Start(_ context.Context, label string) error {
	*s.asked = append(*s.asked, "start "+label)
	return s.err
}

func (s stubService) State(_ context.Context, label string) (spec.ServiceJob, error) {
	*s.asked = append(*s.asked, "state "+label)
	return spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning, PID: 4242, Path: "/box/" + label + ".unit"}, s.err
}

func (stubService) Unit(u spec.ServiceUnit) []byte { return []byte("unit " + u.Label) }
func (stubService) Units() ([]string, error)       { return nil, nil }

func (stubService) UnitFile(label string) (string, error) {
	return "/box/" + label + ".unit", nil
}
func (stubService) UnitHolds(path string, body []byte) bool { return path != "" && len(body) > 0 }
func (stubService) UnitProgram(path string) (string, error) { return "/box/bin/skein", nil }
func (stubService) UnitPath(skein, path string, programs ...string) string {
	return skein + ":" + path
}

// The wrapped service returns what the bare one returns, its error
// the very one, the service manager sees the same arguments, and each call to it
// appends one edge event, a failed one with its reason code, while what
// only names or reads a unit file appends none (7.7 rule 10).
//
// What it costs when this fails: a watch loaded, booted out or kicked is in
// no record, or the wrapper changes what up and down did.
func TestWrapService(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, tc := range []struct { //nolint:paralleltest // serial: each WrapService registers into the package's links
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{"ok", nil, spec.OutcomeOK, ""},
		{"refused", errors.New("error 141"), spec.OutcomeFailed, ReasonError},
		{"timed out", context.DeadlineExceeded, spec.OutcomeFailed, ReasonTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []event.Event
			var asked, wrappedAsked []string
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			bare := stubService{err: tc.err, asked: &asked}
			w, err := WrapService(stubService{err: tc.err, asked: &wrappedAsked}, r, ServiceLink())
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			label := bare.Label("acme")
			unit := spec.ServiceUnit{Label: label, Skein: "/box/bin/skein"}
			if err, werr := bare.Install(ctx, unit), w.Install(ctx, unit); !errors.Is(werr, err) {
				t.Errorf("install: %v, want %v", werr, err)
			}
			moved, err := bare.Move(ctx, unit)
			if wmoved, werr := w.Move(ctx, unit); wmoved != moved || !errors.Is(werr, err) {
				t.Errorf("move: %t %v, want %t %v", wmoved, werr, moved, err)
			}
			if err, werr := bare.Remove(ctx, label), w.Remove(ctx, label); !errors.Is(werr, err) {
				t.Errorf("remove: %v, want %v", werr, err)
			}
			if err, werr := bare.Restart(ctx, label), w.Restart(ctx, label); !errors.Is(werr, err) {
				t.Errorf("restart: %v, want %v", werr, err)
			}
			if err, werr := bare.Start(ctx, label), w.Start(ctx, label); !errors.Is(werr, err) {
				t.Errorf("start: %v, want %v", werr, err)
			}
			if err, werr := bare.Enable(ctx, unit), w.Enable(ctx, unit); !errors.Is(werr, err) {
				t.Errorf("enable: %v, want %v", werr, err)
			}
			if err, werr := bare.Disable(ctx, label), w.Disable(ctx, label); !errors.Is(werr, err) {
				t.Errorf("disable: %v, want %v", werr, err)
			}
			job, err := bare.State(ctx, label)
			wjob, werr := w.State(ctx, label)
			if job != wjob || !errors.Is(werr, err) {
				t.Errorf("state: %+v %v, want %+v %v", wjob, werr, job, err)
			}
			if !reflect.DeepEqual(asked, wrappedAsked) {
				t.Errorf("the service manager saw %q, want %q", wrappedAsked, asked)
			}
			// what asks the service manager nothing answers as the bare one, unrecorded
			if w.Label("acme") != label || string(w.Unit(unit)) != string(bare.Unit(unit)) ||
				w.UnitPath("/box/bin", "/box/os") != bare.UnitPath("/box/bin", "/box/os") ||
				!w.UnitHolds("/box/x", []byte("x")) {
				t.Error("a call that asks the service manager nothing answered otherwise than the bare one")
			}
			if f, err := w.UnitFile(label); f != "/box/"+label+".unit" || err != nil {
				t.Errorf("unit file: %q %v", f, err)
			}
			if p, err := w.UnitProgram("/box/x"); p != "/box/bin/skein" || err != nil {
				t.Errorf("unit program: %q %v", p, err)
			}
			ops := []string{"install", "move", "remove", "restart", "start", "enable", "disable", "state"}
			if len(got) != len(ops) {
				t.Fatalf("%d events, want %d", len(got), len(ops))
			}
			for i, op := range ops {
				if e := edgeOf(t, got[i]); e.Adapter != "service" || e.Op != op || e.Outcome != tc.want ||
					e.Reason != tc.reason || e.Target != label {
					t.Errorf("event %+v, want service/%s %s %q on %s", e, op, tc.want, tc.reason, label)
				}
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0] != ServiceLink() {
		t.Errorf("linked: %+v", l)
	}
}
