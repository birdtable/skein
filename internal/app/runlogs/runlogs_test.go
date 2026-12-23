package runlogs_test

import (
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/runlogs"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const head = "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n"

func parse(t *testing.T, name, src string) *roster.Formation {
	t.Helper()
	f, err := rostertree.ParseRoster(name, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// A place's run logs are read from the roster's own clone of its repo, in the
// folder the roster names or the default one; a repo that is not owner/name
// is refused.
//
// What it costs when this fails: a brief reads another repo's run log as the
// team's, or none.
func TestAPlaceIsOpenedInTheRostersClone(t *testing.T) {
	t.Parallel()
	f := parse(t, "skein.toml", head+"[runs]\nrepo = \"acme/hq\"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n")
	d := paths.Dirs{Home: filepath.FromSlash("/person"), Data: filepath.FromSlash("/person/data/skein")}
	src, err := runlogs.SourceWith(d, nil)(f, *f.Runs)
	if err != nil {
		t.Fatal(err)
	}
	clone, err := f.CloneDir(d, "acme/hq")
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := src.(runlog.Git); !ok || g.Clone != clone || g.Repo != "acme/hq" || g.Dir != path.Join("docs", "runs") {
		t.Errorf("%+v, want acme/hq's docs/runs in %s", src, clone)
	}
	if _, err := runlogs.SourceWith(d, nil)(f, roster.Runs{Repo: "hq"}); err == nil {
		t.Error("a repo that is not owner/name")
	}
}

// Every place the roster names is opened, the project's first, and only an
// agent of kind e2e is believed, by the tiers the roster lists.
//
// What it costs when this fails: a push skips its checks on a line a builder
// wrote, or a proven tree is checked again.
func TestTheRostersPlacesAgentsAndTiersReachTheLogs(t *testing.T) {
	t.Parallel()
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	f := parse(t, "skein.toml", head+"[runs]\nrepo = \"acme/hq\"\n[teams.web]\nshare = 0.5\nruns = { repo = \"acme/web\", dir = \"logs\" }\n"+
		"[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\nbuilder-2 = { kind = \"builder\", repo = \"acme/hq\" }\n")
	at := time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC)
	for writer, want := range map[string]bool{"e2e": true, "builder-2": false} {
		var asked []string
		open := func(got *roster.Formation, r roster.Runs) (spec.RunSource, error) {
			if got != f {
				t.Error("opened for another roster")
			}
			asked = append(asked, r.Repo+":"+r.Folder())
			return runlog.Fake{Logs: map[string]string{r.Folder() + "/2026-10-23.md": "E2E (" + writer + "): proven #217 at a36f13f - tree d94de7d: make verify\n"}}, nil
		}
		proof, errs := runlogs.Proofs(t.Context(), f, at.Add(-24*time.Hour), open)
		if _, ok := proof(tree); ok != want || len(errs) != 0 {
			t.Errorf("%s's line proves the tree: %v %v, want %v", writer, ok, errs, want)
		}
		if !slices.Equal(asked, []string{"acme/hq:docs/runs", "acme/web:logs"}) {
			t.Errorf("opened %v", asked)
		}
		commitTree := func(context.Context, string) (string, error) { return tree, nil }
		if _, ok, refused, _ := runlogs.ProofOf(t.Context(), f, tree, at.Add(-24*time.Hour), open, commitTree); ok != want {
			t.Errorf("%s's line: %v, refused %q, want %v", writer, ok, refused, want)
		}
	}
}

// A roster with no [runs] is named by its own file, not skein.toml.
//
// What it costs when this fails: skein proven --file other.toml says
// skein.toml has no [runs], and a person adds [runs] to the wrong roster.
func TestARosterWithNoRunsIsNamedByItsFile(t *testing.T) {
	t.Parallel()
	f := parse(t, "other.toml", head+"[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n")
	if _, errs := runlogs.ReadAll(t.Context(), f, time.Now(), nil); len(errs) != 1 || !strings.HasPrefix(errs[0], "other.toml has no [runs]") {
		t.Errorf("%q", errs)
	}
}
