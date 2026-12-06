package lifecycle_test

import (
	"context"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// cmd is a start's command; the fake launchers only record it.
var cmd = spec.Command{Argv: []string{"agent", "--", "Pick up your next ticket."}}

// One project's agents on two launchers. Each start goes to the
// agent's own, each handle back to the launcher that wrote it, and the
// list is both.
//
// What it costs when this fails: an agent declared on Superset starts in
// tmux, or a close reaches the wrong launcher.
func TestMuxSendsEachAgentToItsLauncher(t *testing.T) {
	ctx := context.Background()
	tm, ss := fakelauncher.New(), fakelauncher.New()
	ss.Label = "superset"
	m := &lifecycle.Mux{Default: "tmux", By: map[string]spec.Launcher{"tmux": tm, "superset": ss}, Pick: func(a string) string {
		if a == "builder" {
			return "superset"
		}
		return ""
	}}
	hub, err := m.Start(ctx, "acme", "hub", cmd)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Start(ctx, "acme", "builder", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if hub.Launcher != tm.Name() || b.Launcher != "superset" {
		t.Fatalf("hub on %s, builder on %s", hub.Launcher, b.Launcher)
	}
	hs, err := m.List(ctx, "acme")
	if err != nil || len(hs) != 2 {
		t.Fatalf("list: %v %+v", err, hs)
	}
	if err := m.Close(ctx, b, 0); err != nil {
		t.Fatal(err)
	}
	if left, _ := ss.List(ctx, "acme"); len(left) != 0 {
		t.Errorf("the builder is still in its launcher: %+v", left)
	}
	if left, _ := tm.List(ctx, "acme"); len(left) != 1 {
		t.Errorf("the hub was closed too: %+v", left)
	}
	if got := m.Names(); strings.Join(got, ",") != "tmux,superset" {
		t.Errorf("names %v", got)
	}
}
