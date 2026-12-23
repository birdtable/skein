package gitread

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// wayClone is a clone that is one commit behind its origin, whose .gitignore
// ignores *.local. Before the commit the origin holds the files of was, and
// the commit takes out gone and writes the files of now.
func wayClone(t *testing.T, was, gone, now []string) string {
	t.Helper()
	root := isolate.TempDir(t)
	origin, seed, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	must(t, os.WriteFile(filepath.Join(seed, ".gitignore"), []byte("*.local\n"), 0o600))
	for _, f := range was {
		writeIn(t, seed, f)
	}
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "HEAD:main")
	gitIn(t, root, "clone", "-q", origin, clone)
	for _, f := range gone {
		gitIn(t, seed, "rm", "-q", "--", f)
	}
	for _, f := range now {
		writeIn(t, seed, f)
		must(t, os.WriteFile(filepath.Join(seed, f), []byte("pushed\n"), 0o600))
	}
	gitIn(t, seed, "add", "-f", ".")
	gitIn(t, seed, "commit", "-q", "-m", "b")
	gitIn(t, seed, "push", "-q", "origin", "HEAD:main")
	gitIn(t, clone, "fetch", "-q", "origin")
	return clone
}

// A checkout fast-forwards past what the incoming commits do not touch, and
// is kept back by what they do: a tracked path it has changed, and a file git
// does not track where they write one, an ignored file too, which git itself
// replaces without a word. A file those commits take out is not in the way of
// what they write in its place.
//
// What it costs when this fails: an edit nobody pushed to keeps a roster
// clone hundreds of commits behind, or a fast-forward writes over a person's
// file that no commit holds.
func TestOnlyWhatTheIncomingCommitsWriteIsInTheWay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name           string
		was, gone, now []string
		mine           []string // written in the clone, not committed
		inWay          []string
		ff             bool
	}{
		{"an edit the commits do not touch", []string{"skein.toml", "card.md"}, nil, []string{"card.md"}, []string{"skein.toml"}, nil, true},
		{"an edit they change too", []string{"skein.toml", "card.md"}, nil, []string{"skein.toml", "card.md"}, []string{"skein.toml"}, []string{"skein.toml"}, false},
		{"an edit of a file they take out", []string{"skein.toml", "card.md"}, []string{"card.md"}, nil, []string{"card.md"}, []string{"card.md"}, false},
		{"an untracked file they do not write", []string{"skein.toml"}, nil, []string{"plan/a.md"}, []string{"plan/b.md"}, nil, true},
		{"an untracked file they write", []string{"skein.toml"}, nil, []string{"plan/a.md"}, []string{"plan/a.md"}, []string{"plan/a.md"}, false},
		{"an ignored file they write", []string{"skein.toml"}, nil, []string{"notes.local"}, []string{"notes.local"}, []string{"notes.local"}, false},
		{"an untracked file where they write a folder", []string{"skein.toml"}, nil, []string{"plan/a.md"}, []string{"plan"}, []string{"plan"}, false},
		{"an ignored file in a folder where they write a file", []string{"skein.toml"}, nil, []string{"plan"}, []string{"plan/x.local"}, []string{"plan"}, false},
		{"a tracked file they make a folder", []string{"skein.toml", "plan"}, []string{"plan"}, []string{"plan/a.md"}, nil, nil, true},
		{"a tracked folder they make a file", []string{"skein.toml", "plan/a.md"}, []string{"plan/a.md"}, []string{"plan"}, nil, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			clone := wayClone(t, c.was, c.gone, c.now)
			for _, f := range c.mine {
				writeIn(t, clone, f)
				must(t, os.WriteFile(filepath.Join(clone, f), []byte("mine\n"), 0o600))
			}
			l, err := LagOf(context.Background(), clone)
			if err != nil {
				t.Fatal(err)
			}
			if l.Behind != 1 || l.FastForward() != c.ff || !slices.Equal(l.InWay(), c.inWay) {
				t.Errorf("fast-forward %v past %v, want %v past %v: %+v", l.FastForward(), l.InWay(), c.ff, c.inWay, l)
			}
			for _, p := range c.inWay {
				if !strings.Contains(l.Why(), p+" is ") {
					t.Errorf("why %q does not name %s", l.Why(), p)
				}
			}
		})
	}
}

// A file renamed only in its letters' case is the tracked file under its new
// name where the disk holds one file for both, and never in its own way.
//
// What it costs when this fails: on Windows and macOS a pushed rename of
// README.md to readme.md keeps every roster clone behind for good.
func TestARenameOfOnlyTheCaseIsNotInItsOwnWay(t *testing.T) {
	t.Parallel()
	clone := wayClone(t, []string{"skein.toml", "README.md"}, []string{"README.md"}, []string{"readme.md"})
	if l, err := LagOf(context.Background(), clone); err != nil || !l.FastForward() {
		t.Errorf("%+v %v, want a clone that fast-forwards", l, err)
	}
}

// A checkout in the middle of a merge of its own does not fast-forward,
// whatever its paths are.
//
// What it costs when this fails: skein tries a merge over a person's
// unfinished one each round.
func TestAnUnfinishedMergeDoesNotFastForward(t *testing.T) {
	t.Parallel()
	clone := wayClone(t, []string{"skein.toml", "card.md"}, nil, []string{"card.md"})
	for _, side := range []string{"one", "two"} {
		gitIn(t, clone, "checkout", "-q", "-b", side, "main")
		must(t, os.WriteFile(filepath.Join(clone, "skein.toml"), []byte(side+"\n"), 0o600))
		gitIn(t, clone, "commit", "-q", "-am", side)
	}
	gitIn(t, clone, "checkout", "-q", "main")
	gitIn(t, clone, "read-tree", "--empty")
	gitIn(t, clone, "read-tree", "-i", "-m", "main", "one", "two") // both sides' skein.toml, unmerged in the index
	l, err := LagOf(context.Background(), clone)
	if err != nil || l.FastForward() || !strings.Contains(l.Why(), "a merge of its own is not finished") {
		t.Errorf("%+v %v %q, want it kept back by its own merge", l, err, l.Why())
	}
}

// In a shallow clone, whose incoming paths gitrun does not list, every edit
// keeps the checkout back, and one with none still fast-forwards.
//
// What it costs when this fails: a fleet's shallow roster clone is never
// brought up to date, or is merged over an edit nobody compared.
func TestAShallowClonesEditsAreAllInTheWay(t *testing.T) {
	t.Parallel()
	clone := wayClone(t, []string{"skein.toml", "card.md"}, nil, []string{"card.md"})
	must(t, os.WriteFile(filepath.Join(clone, ".git", "shallow"), []byte(gitIn(t, clone, "rev-parse", "HEAD")+"\n"), 0o600))
	if l, err := LagOf(context.Background(), clone); err != nil || !l.FastForward() {
		t.Errorf("no edit: %+v %v, want a clone that fast-forwards", l, err)
	}
	must(t, os.WriteFile(filepath.Join(clone, "skein.toml"), []byte("mine\n"), 0o600))
	if l, err := LagOf(context.Background(), clone); err != nil || l.FastForward() || !strings.Contains(l.Why(), "skein.toml is changed and not committed, and a shallow clone does not say") {
		t.Errorf("an edit: %+v %v %q, want it kept back", l, err, l.Why())
	}
}

// A file that stood in the way is not said to once it is gone, though its
// going moves no file of git's.
//
// What it costs when this fails: a person moves the file the note named, and
// the clone stays behind with the same note until the next push.
func TestWhatWasInTheWayIsReadAgain(t *testing.T) {
	t.Parallel()
	clone := wayClone(t, []string{"skein.toml"}, nil, []string{"notes.local"})
	mine := filepath.Join(clone, "notes.local")
	must(t, os.WriteFile(mine, []byte("mine\n"), 0o600))
	past := time.Now().Add(-time.Hour) // settled, so what the clone's files show is kept
	for _, f := range gitFiles(clone) {
		_ = os.Chtimes(f, past, past) // a file git has not made
	}
	if l, err := KeptLag(context.Background(), clone); err != nil || !slices.Equal(l.InWay(), []string{"notes.local"}) {
		t.Fatalf("%+v %v, want notes.local in the way", l, err)
	}
	must(t, os.Remove(mine))
	_ = os.Chtimes(clone, past, past) // as if it lay deeper than the clone's own folder
	if l, err := KeptLag(context.Background(), clone); err != nil || !l.FastForward() {
		t.Errorf("%+v %v, want a clone that fast-forwards once the file is gone", l, err)
	}
}
