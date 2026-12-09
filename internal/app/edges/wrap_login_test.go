package edges

import (
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// boxLoginLink is a runtime's login row, as cmd/skein's wiring names one.
func boxLoginLink() Link {
	return Link{Adapter: "runtime/box/login", Direction: "in, local file",
		Protocol: "file read: whether a config home names an account, presence only",
		R9:       "closed for a start: an unread login blocks it as a missing one does (R5, R9)"}
}

// The wrapped login reader returns what the bare one returns, the reader
// sees the same arguments, and each reading appends one edge event of the
// home's label, never its folder: ok where it was read, Yes or No, and
// failed with its reason code where it is Unread (7.7 rule 10).
//
// What it costs when this fails: a home's sign-in read for a start
// is in no record, or the wrapper changes whether a start goes.
func TestWrapLogin(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, tc := range []struct { //nolint:paralleltest // serial: each WrapLogin registers into the package's links
		name   string
		got    spec.Tri
		want   spec.Outcome
		reason string
	}{
		{"signed in", spec.Yes, spec.OutcomeOK, ""},
		{"not signed in", spec.No, spec.OutcomeOK, ""},
		{"unread", spec.Unread, spec.OutcomeFailed, ReasonError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []event.Event
			var asked, wrappedAsked []string
			stub := func(seen *[]string) func(string, string, bool) access.Access {
				return func(label, dir string, def bool) access.Access {
					d := "other"
					if def {
						d = "default"
					}
					*seen = append(*seen, label+" "+dir+" "+d)
					return access.Access{Check: "box", Of: "home " + label, Got: tc.got, Detail: "its own words"}
				}
			}
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			read, err := WrapLogin(stub(&wrappedAsked), r, boxLoginLink())
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range []struct {
				label, dir string
				def        bool
			}{{"work", "/box/.box-work", false}, {"main", "/box/.box", true}} {
				if a, w := stub(&asked)(h.label, h.dir, h.def), read(h.label, h.dir, h.def); a != w {
					t.Errorf("login of %s: %+v, want %+v", h.label, w, a)
				}
			}
			if !reflect.DeepEqual(asked, wrappedAsked) {
				t.Errorf("the reader saw %q, want %q", wrappedAsked, asked)
			}
			if len(got) != 2 {
				t.Fatalf("%d events, want 2", len(got))
			}
			for i, label := range []string{"work", "main"} {
				if e := edgeOf(t, got[i]); e.Adapter != "runtime/box/login" || e.Op != "login" || e.Target != label ||
					e.Outcome != tc.want || e.Reason != tc.reason {
					t.Errorf("event %+v, want runtime/box/login/login on %s %s %q", e, label, tc.want, tc.reason)
				}
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0] != boxLoginLink() {
		t.Errorf("linked: %+v", l)
	}
}
