package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubArmer answers armed, or err when set, and records each call.
type stubArmer struct {
	err   error
	asked *[]string
}

func (s stubArmer) Armed(_ context.Context, dir, folder, from string) (bool, string, error) {
	*s.asked = append(*s.asked, "armed "+dir+" "+folder+" "+from)
	return s.err == nil, "core.hooksPath is not set", s.err
}

func (s stubArmer) Arm(_ context.Context, dir, folder, from string) error {
	*s.asked = append(*s.asked, "arm "+dir+" "+folder+" "+from)
	return s.err
}

// The wrapped armer returns what hatch underneath returns, its error the
// very one, hatch sees the same clone, folder and ref, and each call
// appends one hatch edge event, a failed one with its reason (7.7 rule 10,
// #3482).
//
// What it costs when this fails: an arm that failed is in no record, or
// the wrapper changes what doctor says of a clone.
func TestWrapArmer(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, tc := range []struct { //nolint:paralleltest // serial: each WrapArmer registers into the package's links
		name string
		err  error
		want spec.Outcome
	}{
		{"ok", nil, spec.OutcomeOK},
		{"no hatch", spec.ErrNoArmer, spec.OutcomeFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []event.Event
			var asked, wrappedAsked []string
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			bare := stubArmer{err: tc.err, asked: &asked}
			w, err := WrapArmer(stubArmer{err: tc.err, asked: &wrappedAsked}, r, ArmerLink())
			if err != nil {
				t.Fatal(err)
			}
			ok, why, err := bare.Armed(context.Background(), "/box/acme", ".githooks", "refs/remotes/origin/main")
			wok, wwhy, werr := w.Armed(context.Background(), "/box/acme", ".githooks", "refs/remotes/origin/main")
			if ok != wok || why != wwhy || !errors.Is(werr, err) {
				t.Errorf("armed: %v %q %v, want %v %q %v", wok, wwhy, werr, ok, why, err)
			}
			if err, werr := bare.Arm(context.Background(), "/box/acme", ".githooks", "refs/remotes/origin/main"),
				w.Arm(context.Background(), "/box/acme", ".githooks", "refs/remotes/origin/main"); !errors.Is(werr, err) {
				t.Errorf("arm: %v, want %v", werr, err)
			}
			if !reflect.DeepEqual(asked, wrappedAsked) {
				t.Errorf("hatch saw %q, want %q", wrappedAsked, asked)
			}
			if len(got) != 2 {
				t.Fatalf("%d events, want two", len(got))
			}
			for i, op := range []string{"armed", "arm"} {
				if e := edgeOf(t, got[i]); e.Adapter != "hatch" || e.Op != op || e.Outcome != tc.want {
					t.Errorf("event %+v, want hatch/%s %s", e, op, tc.want)
				}
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0] != ArmerLink() {
		t.Errorf("linked: %+v", l)
	}
}
