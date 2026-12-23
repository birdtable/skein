package edges

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// boxTitlesLink is a launcher's titles row, as cmd/skein's wiring names one.
func boxTitlesLink() Link {
	return Link{Adapter: "box/titles", Direction: localExecAndFiles, Protocol: "process: box snapshot --json",
		R9: "open: titles unread add no description to the sessions skein did not start"}
}

// The wrapped titles' Runner returns what the bare one returns, its error
// the very one, the program sees the same argv, and each run appends one edge
// event of the titles' adapter, the subcommand as its op and the bytes read,
// a failed one with its reason code (7.7 rule 10).
//
// What it costs when this fails: the view asks the launcher for every
// terminal on the machine and no record says so, or the wrapper changes
// the titles the view shows.
func TestWrapTitles(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	snapshot := []byte(`{"workspaces":[{"terminals":[{"title":"◑ hub"}]}]}`)
	for _, tc := range []struct { //nolint:paralleltest // serial: each WrapTitles registers into the package's links
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{"ok", nil, spec.OutcomeOK, ""},
		{"exit 1", errors.New("box: exit status 1"), spec.OutcomeFailed, ReasonError},
		{"timed out", context.DeadlineExceeded, spec.OutcomeFailed, ReasonTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []event.Event
			var asked, wrappedAsked [][]string
			stub := func(seen *[][]string) spec.Runner {
				return func(_ context.Context, argv []string) ([]byte, error) {
					*seen = append(*seen, argv)
					return snapshot, tc.err
				}
			}
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			run, err := WrapTitles(stub(&wrappedAsked), r, boxTitlesLink())
			if err != nil {
				t.Fatal(err)
			}
			argv := []string{"box", "snapshot", "--json"}
			out, err := stub(&asked)(context.Background(), argv)
			wout, werr := run(context.Background(), argv)
			if !bytes.Equal(out, wout) || !errors.Is(werr, err) {
				t.Errorf("snapshot: %q %v, want %q %v", wout, werr, out, err)
			}
			if !reflect.DeepEqual(asked, wrappedAsked) {
				t.Errorf("the program saw %q, want %q", wrappedAsked, asked)
			}
			if len(got) != 1 {
				t.Fatalf("%d events, want 1", len(got))
			}
			e := edgeOf(t, got[0])
			if e.Adapter != "box/titles" || e.Op != "snapshot" || e.Target != "box" ||
				e.Outcome != tc.want || e.Reason != tc.reason || e.BytesIn == nil || *e.BytesIn != int64(len(snapshot)) {
				t.Errorf("event %+v, want box/titles/snapshot on box %s %q, %d bytes in", e, tc.want, tc.reason, len(snapshot))
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0] != boxTitlesLink() {
		t.Errorf("linked: %+v", l)
	}
}
