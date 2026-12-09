package edges

import (
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubMachine answers with fixed values, and ReadConfig with err.
type stubMachine struct{ err error }

// info and config stand for the adapters' types.
type info struct {
	Cores    int
	Pressure string
}
type config struct{ Path string }

var errNoConfig = errors.New("no machine.toml")

func (stubMachine) Read() info { return info{Cores: 8, Pressure: "normal"} }
func (s stubMachine) ReadConfig(string) (config, error) {
	return config{}, s.err
}

// The wrapped machine returns what the unwrapped one returns for every
// method, appends one edge event per call, and a failed call carries its
// reason code.
func TestWrapMachine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{"ok", nil, spec.OutcomeOK, ""},
		{"failed", errNoConfig, spec.OutcomeFailed, ReasonError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []event.Event
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			inner := stubMachine{err: tc.err}
			w := WrapMachine[info, config](inner, r)
			if !reflect.DeepEqual(inner.Read(), w.Read()) {
				t.Error("Read differs")
			}
			wc, werr := w.ReadConfig("/m.toml")
			ic, ierr := inner.ReadConfig("/m.toml")
			if !reflect.DeepEqual(ic, wc) || !errors.Is(werr, ierr) {
				t.Errorf("ReadConfig differs: %v %v", werr, ierr)
			}
			ops := []string{"read", "readconfig"}
			if len(got) != len(ops) {
				t.Fatalf("%d events, want %d", len(got), len(ops))
			}
			for i, op := range ops {
				e := edgeOf(t, got[i])
				want, reason := spec.OutcomeOK, ""
				if op == "readconfig" {
					want, reason = tc.want, tc.reason
				}
				if e.Adapter != "machine" || e.Op != op || e.Outcome != want || e.Reason != reason {
					t.Errorf("%s: event %+v, want %s %q", op, e, want, reason)
				}
			}
		})
	}
	found := false
	for _, l := range Linked() {
		found = found || l.Adapter == "machine"
	}
	if !found {
		t.Error("machine is not in Linked after WrapMachine")
	}
}
