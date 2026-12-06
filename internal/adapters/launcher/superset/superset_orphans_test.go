package superset

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ArchiveOrphan handed a workspace a person made, with no tag of skein's,
// refuses it with ErrKept and the reason, and archives nothing: Superset's
// calls hold no archive, the outside list is what it was, and the orphans
// are what they were.
//
// What it costs when this fails: a caller that hands ArchiveOrphan an
// outside workspace reads nil as archived, and says so, while the person's
// workspace is still there; or skein archives it.
func TestArchiveOrphanRefusesAnOutsideWorkspace(t *testing.T) { //nolint:paralleltest // the fake is named by t.Setenv, which a parallel test may not call
	s, dir, _ := fiveInAcme(t)
	ctx := context.Background()
	byHand(t, "--project", acmeProject, "--name", "notes", "--checkout", "local")
	outside, err := s.Outside(ctx, "acme")
	if err != nil || len(outside) != 1 || outside[0].Name != "notes" {
		t.Fatalf("outside: %v %+v", err, outside)
	}
	none := func(string) bool { return false }
	before, err := s.Orphans(ctx, "acme", none)
	if err != nil {
		t.Fatal(err)
	}

	o := outside[0]
	err = s.ArchiveOrphan(ctx, "acme", spec.Orphan{Launcher: o.Launcher, Agent: "notes", Key: o.Key, Name: o.Name})
	if !errors.Is(err, spec.ErrKept) || !strings.Contains(err.Error(), "notes: it carries no tag of skein's") {
		t.Errorf("ArchiveOrphan of an outside workspace: %v, want ErrKept with its reason", err)
	}
	if c := calledSuperset(t, dir); strings.Contains(c, "workspaces archive") {
		t.Errorf("a workspace was archived:\n%s", c)
	}
	if again, err := s.Outside(ctx, "acme"); err != nil || !reflect.DeepEqual(again, outside) {
		t.Errorf("outside after the refusal: %v %+v, want %+v", err, again, outside)
	}
	if after, err := s.Orphans(ctx, "acme", none); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("orphans after the refusal: %v %+v, want %+v", err, after, before)
	}
}
