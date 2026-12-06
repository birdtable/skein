package superset

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The fake's ids for acme's and tidy's Superset projects.
const (
	acmeProject = "a0000000-0000-4000-8000-000000000001"
	tidyProject = "a0000000-0000-4000-8000-000000000002"
)

// byHand makes a workspace through the fake as a person would, with args.
func byHand(t *testing.T, args ...string) {
	t.Helper()
	argv := append([]string{"workspaces", "create", "--local"}, args...)
	c := exec.Command(os.Getenv("SKEIN_SUPERSET"), append(argv, "--json")...) //nolint:gosec // the test's own fake
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

// Superset's Outside is every workspace in the project's
// Superset project with no label of skein's: not the ones skein made, not
// acme-stray that a person made with skein's tag (the orphan sweep names that
// one), not
// one labelled for another skein project, not another Superset project's and
// not a session workspace, which is in no project. None of them is ever an
// orphan or archived, and the orphans are what they were. Unread is never
// an empty list.
//
// What it costs when this fails: skein archives or closes a workspace a
// person made, or says no one else is there when it could not look.
func TestOutside(t *testing.T) {
	s, dir, _ := fiveInAcme(t)
	ctx := context.Background()
	byHand(t, "--project", acmeProject, "--name", "notes", "--checkout", "local")
	byHand(t, "--project", acmeProject, "--name", "acme-builder-9", "--checkout", "local")
	byHand(t, "--project", acmeProject, "--name", "tidy-hub", "--tag", "skein:tidy", "--checkout", "local")
	byHand(t, "--project", tidyProject, "--name", "elsewhere", "--checkout", "local")
	byHand(t, "--session", "--name", "scratch")

	got, err := s.Outside(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, o := range got {
		names = append(names, o.Name)
		if o.Launcher != "superset" || !strings.HasPrefix(o.Key, "00000000-") {
			t.Errorf("outside: %+v", o)
		}
	}
	if want := []string{"acme-builder-9", "notes"}; !reflect.DeepEqual(names, want) {
		t.Errorf("outside: %v, want %v", names, want)
	}

	none := func(string) bool { return false }
	orphans, err := s.Orphans(ctx, "acme", none)
	if err != nil {
		t.Fatal(err)
	}
	var orphaned []string
	for _, o := range orphans {
		orphaned = append(orphaned, o.Name)
	}
	if want := []string{"acme-builder-2", "acme-live", "acme-mine", "acme-old", "acme-stray", "acme-tree"}; !reflect.DeepEqual(orphaned, want) {
		t.Errorf("orphans changed: %v, want %v", orphaned, want)
	}
	// Handed to ArchiveOrphan as an orphan anyway, under the agent its name
	// reads as, neither is archived: the archive reads only skein's tagged
	// workspaces, so it never reaches one.
	for _, o := range got {
		_ = s.ArchiveOrphan(ctx, "acme", spec.Orphan{Launcher: o.Launcher, Agent: strings.TrimPrefix(o.Name, "acme-"), Key: o.Key, Name: o.Name})
	}
	if c := calledSuperset(t, dir); strings.Contains(c, "workspaces archive") {
		t.Errorf("a workspace was archived:\n%s", c)
	}
	if again, err := s.Outside(ctx, "acme"); err != nil || !reflect.DeepEqual(again, got) {
		t.Errorf("after the archives: %v %+v", err, again)
	}

	if got, err := s.Outside(ctx, "tidy"); err != nil || len(got) != 1 || got[0].Name != "elsewhere" {
		t.Errorf("tidy's: %v %+v", err, got)
	}

	t.Setenv("SKEIN_FAKE_SUPERSET_EMPTY", "1")
	if got, err := s.Outside(ctx, "acme"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("read, and none: %v %#v", err, got)
	}
	for _, fail := range []string{"workspaces list", "projects list"} {
		t.Run(fail, func(t *testing.T) {
			t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", fail)
			fresh := &Launcher{Run: Exec, Records: s.Records}
			got, err := fresh.Outside(ctx, "acme")
			if !errors.Is(err, spec.ErrOutsideUnread) || got != nil || !strings.Contains(err.Error(), "superset") {
				t.Errorf("unread: %v %+v", err, got)
			}
		})
	}
}
