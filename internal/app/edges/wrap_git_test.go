package edges

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubGit answers every method with fixed values, or err when set.
type stubGit struct{ err error }

func (s stubGit) FetchIfOld(context.Context, string, time.Duration, time.Time) (time.Time, error) {
	return time.Unix(100, 0).UTC(), s.err
}
func (s stubGit) Files(context.Context, string, string) ([]string, error) {
	return []string{"a"}, s.err
}
func (s stubGit) Show(context.Context, string, string) ([]byte, error) { return []byte("hello"), s.err }
func (s stubGit) Blobs(context.Context, string, string) (map[string]string, error) {
	return map[string]string{"a": "1"}, s.err
}
func (s stubGit) Blame(context.Context, string, string) ([]spec.Blamed, error) {
	return []spec.Blamed{{Text: "x"}}, s.err
}
func (s stubGit) Status(context.Context, string) (spec.Worktree, error) {
	return spec.Worktree{Branch: "main"}, s.err
}
func (s stubGit) NoRemote(context.Context, string) ([]string, error) { return []string{"p"}, s.err }
func (s stubGit) Root(context.Context, string) (string, error)       { return "/r", s.err }
func (s stubGit) LastCommit(context.Context, string, []string) (spec.LastCommit, error) {
	return spec.LastCommit{SHA: "c1", Clean: spec.Yes}, s.err
}

// callGit runs every method of g, and returns the results as a slice.
func callGit(g spec.Git) []any {
	ctx := context.Background()
	var out []any
	add := func(v any, err error) { out = append(out, v, err) }
	add(g.FetchIfOld(ctx, "/c", time.Hour, time.Unix(0, 0)))
	add(g.Files(ctx, "/c", "d"))
	add(g.Show(ctx, "/c", "f"))
	add(g.Blobs(ctx, "/c", "d"))
	add(g.Blame(ctx, "/c", "f"))
	add(g.Status(ctx, "/w"))
	add(g.NoRemote(ctx, "/w"))
	add(g.Root(ctx, "/w"))
	add(g.LastCommit(ctx, "/r", []string{"skein.toml"}))
	return out
}

// The wrapped git returns what the unwrapped one returns for every method,
// appends one edge event per call, and a failed call carries its reason
// code.
func TestWrapGit(t *testing.T) {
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
			var got []event.Event
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			inner := stubGit{err: tc.err}
			if want, have := callGit(inner), callGit(WrapGit(inner, r)); !reflect.DeepEqual(want, have) {
				t.Fatalf("wrapped results differ:\nwant %v\nhave %v", want, have)
			}
			ops := []string{"fetch", "files", "show", "blobs", "blame", "status", "noremote", "root", "lastcommit"}
			if len(got) != len(ops) {
				t.Fatalf("%d events, want one per method (%d)", len(got), len(ops))
			}
			for i, op := range ops {
				e := edgeOf(t, got[i])
				if e.Adapter != "git" || e.Op != op || e.Outcome != tc.want || e.Reason != tc.reason {
					t.Errorf("%s: event %+v, want git/%s %s %q", op, e, op, tc.want, tc.reason)
				}
			}
		})
	}
	found := false
	for _, l := range Linked() {
		found = found || l.Adapter == "git"
	}
	if !found {
		t.Error("git is not in Linked after WrapGit")
	}
}

// The wrapped read of a clean tree returns what the read returns, and
// appends one edge event per read, a failed one with its reason code.
func TestWrapCleanTree(t *testing.T) {
	t.Parallel()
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
			t.Parallel()
			var got []event.Event
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			read := WrapCleanTree(func(_ context.Context, dir string) (string, string, error) {
				return "tree-of-" + dir, "", tc.err
			}, r)
			tree, why, err := read(context.Background(), "/w")
			if tree != "tree-of-/w" || why != "" || err != tc.err { //nolint:errorlint // the same error, handed back
				t.Fatalf("read %q %q %v, want what the read returned", tree, why, err)
			}
			if len(got) != 1 {
				t.Fatalf("%d events, want one", len(got))
			}
			if e := edgeOf(t, got[0]); e.Op != "cleantree" || e.Outcome != tc.want || e.Reason != tc.reason {
				t.Errorf("the edge %+v, want op cleantree, %s %q", e, tc.want, tc.reason)
			}
		})
	}
}
