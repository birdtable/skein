package edges

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// stubGitWrite answers each write with err, copies the first of the files
// an include names, and records each call.
type stubGitWrite struct {
	err   error
	asked *[]string
}

func (s stubGitWrite) Clone(_ context.Context, url, dir string) error {
	*s.asked = append(*s.asked, "clone "+url+" "+dir)
	return s.err
}

func (s stubGitWrite) WorktreeAdd(_ context.Context, main, dir, branch string, base workspace.Ref, create bool) error {
	c := "reuse"
	if create {
		c = "create"
	}
	*s.asked = append(*s.asked, "worktree "+main+" "+dir+" "+branch+" "+base.Name+" "+base.Commit+" "+c)
	return s.err
}

func (s stubGitWrite) Include(_ context.Context, main, dir string, files []string) ([]string, error) {
	*s.asked = append(*s.asked, "include "+main+" "+dir)
	return files[:1], s.err
}

func (s stubGitWrite) FastForward(_ context.Context, clone, branch, lock string) error {
	*s.asked = append(*s.asked, "ff "+clone+" "+branch+" "+lock)
	return s.err
}

func (stubGitWrite) Flipped(context.Context, string) bool { return false }

func (s stubGitWrite) UnflipBare(_ context.Context, clone, lock string) error {
	*s.asked = append(*s.asked, "unflip "+clone+" "+lock)
	return s.err
}

func (s stubGitWrite) WorktreeRemove(_ context.Context, main, dir string) error {
	*s.asked = append(*s.asked, "remove "+main+" "+dir)
	return s.err
}

func (s stubGitWrite) Commit(_ context.Context, c workspace.FileCommit) error {
	*s.asked = append(*s.asked, "commit "+c.Dir+" "+strings.Join(c.Files, " "))
	return s.err
}

// The wrapped git write returns what git underneath returns, its error the
// very one, git sees the same arguments, and each call appends one edge
// event, a failed one with its reason code (7.7 rule 10).
//
// What it costs when this fails: a clone or a worktree a start made, or a
// worktree a remove took away, is in no record, or the wrapper changes what
// it did.
func TestWrapGitWrite(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, tc := range []struct { //nolint:paralleltest // serial: each WrapGitWrite registers into the package's links
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{"ok", nil, spec.OutcomeOK, ""},
		{"locked", workspace.ErrLocked, spec.OutcomeFailed, ReasonError},
		{"timed out", context.DeadlineExceeded, spec.OutcomeFailed, ReasonTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []event.Event
			var asked, wrappedAsked []string
			r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
			bare := stubGitWrite{err: tc.err, asked: &asked}
			w, err := WrapGitWrite(stubGitWrite{err: tc.err, asked: &wrappedAsked}, r, GitWriteLink())
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			base := workspace.Ref{Name: "main", Commit: "abc123"}
			if err, werr := bare.Clone(ctx, "https://example.com/acme.git", "/box/acme"),
				w.Clone(ctx, "https://example.com/acme.git", "/box/acme"); !errors.Is(werr, err) {
				t.Errorf("clone: %v, want %v", werr, err)
			}
			if err, werr := bare.WorktreeAdd(ctx, "/box/acme", "/box/agents/builder-2", "acme/builder-2", base, true),
				w.WorktreeAdd(ctx, "/box/acme", "/box/agents/builder-2", "acme/builder-2", base, true); !errors.Is(werr, err) {
				t.Errorf("worktree add: %v, want %v", werr, err)
			}
			files := []string{".env", ".tool-versions"}
			copied, err := bare.Include(ctx, "/box/acme", "/box/agents/builder-2", files)
			wcopied, werr := w.Include(ctx, "/box/acme", "/box/agents/builder-2", files)
			if !reflect.DeepEqual(copied, wcopied) || !errors.Is(werr, err) {
				t.Errorf("include: %q %v, want %q %v", wcopied, werr, copied, err)
			}
			if err, werr := bare.FastForward(ctx, "/box/fleet", "main", "/box/fleet/.git/index.lock"),
				w.FastForward(ctx, "/box/fleet", "main", "/box/fleet/.git/index.lock"); !errors.Is(werr, err) {
				t.Errorf("fast-forward: %v, want %v", werr, err)
			}
			if err, werr := bare.UnflipBare(ctx, "/box/acme", "/box/acme/.git/config.lock"),
				w.UnflipBare(ctx, "/box/acme", "/box/acme/.git/config.lock"); !errors.Is(werr, err) {
				t.Errorf("unflip bare: %v, want %v", werr, err)
			}
			if err, werr := bare.WorktreeRemove(ctx, "/box/acme", "/box/agents/builder-2"),
				w.WorktreeRemove(ctx, "/box/acme", "/box/agents/builder-2"); !errors.Is(werr, err) {
				t.Errorf("worktree remove: %v, want %v", werr, err)
			}
			c := workspace.FileCommit{Dir: "/box/acme", Files: []string{"skein.toml"}}
			if err, werr := bare.Commit(ctx, c), w.Commit(ctx, c); !errors.Is(werr, err) {
				t.Errorf("commit: %v, want %v", werr, err)
			}
			if !reflect.DeepEqual(asked, wrappedAsked) {
				t.Errorf("git saw %q, want %q", wrappedAsked, asked)
			}
			ops := []string{"clone", "worktree add", "include", "fast-forward", "unflip bare", "worktree remove", "commit"}
			if len(got) != len(ops) {
				t.Fatalf("%d events, want %d", len(got), len(ops))
			}
			for i, op := range ops {
				if e := edgeOf(t, got[i]); e.Adapter != "git/write" || e.Op != op || e.Outcome != tc.want || e.Reason != tc.reason {
					t.Errorf("event %+v, want git/write/%s %s %q", e, op, tc.want, tc.reason)
				}
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0] != GitWriteLink() {
		t.Errorf("linked: %+v", l)
	}
}
