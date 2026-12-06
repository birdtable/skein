package edges

import (
	"context"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubHooks answers with one finding, or err when set, and records the
// folder and PATH it was asked for.
type stubHooks struct {
	err   error
	asked *[]string
}

func (s stubHooks) HookFindings(_ context.Context, dir, path string) ([]spec.HookFinding, error) {
	*s.asked = append(*s.asked, dir+" "+path)
	return []spec.HookFinding{{Hook: "pre-commit", Kind: spec.HookNoOp}}, s.err
}

// The wrapped hook reader returns what the reader underneath returns, its
// error the very one, the reader sees the same folder and PATH, and each
// read appends one git/hooks edge event, a failed one with its reason code.
//
// What it costs when this fails: a doctor run whose hook read failed is in
// no record, or the wrapper changes the findings doctor says.
func TestWrapHooks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{"ok", nil, spec.OutcomeOK, ""},
		{"failed", context.DeadlineExceeded, spec.OutcomeFailed, ReasonTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []spool.Event
			var asked, wrappedAsked []string
			r := &Recorder{Append: func(e spool.Event) error { got = append(got, e); return nil }}
			want, wantErr := stubHooks{err: tc.err, asked: &asked}.HookFindings(context.Background(), "/w", "/box/bin")
			have, haveErr := WrapHooks(stubHooks{err: tc.err, asked: &wrappedAsked}, r).HookFindings(context.Background(), "/w", "/box/bin")
			if !reflect.DeepEqual(want, have) || !reflect.DeepEqual(wantErr, haveErr) || !reflect.DeepEqual(asked, wrappedAsked) {
				t.Fatalf("wrapped: %v %v asked %q, want %v %v asked %q", have, haveErr, wrappedAsked, want, wantErr, asked)
			}
			if len(got) != 1 {
				t.Fatalf("%d events, want one", len(got))
			}
			if e := edgeOf(t, got[0]); e.Adapter != "git" || e.Op != "hooks" || e.Outcome != tc.want || e.Reason != tc.reason {
				t.Errorf("event %+v, want git/hooks %s %q", e, tc.want, tc.reason)
			}
		})
	}
}
