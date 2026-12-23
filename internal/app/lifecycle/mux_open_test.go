package lifecycle_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/claudebg"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// skein agent attach asks the launcher that holds the session. A project on
// two launchers opens each agent's session through the launcher its handle
// names, and a handle no launcher in use holds, or one its launcher does not
// hold, opens nothing.
//
// What it costs when this fails: skein agent attach prints tmux's attach for a
// session Superset holds, and the person's terminal attaches to nothing.
func TestTheMuxOpensThroughTheLauncherThatHoldsIt(t *testing.T) {
	ctx := context.Background()
	m, tm, ss := twoLaunchers()
	m.Pick = func(a string) string {
		if a == "builder" {
			return "superset"
		}
		return ""
	}
	hub, err := m.Start(ctx, "acme", "hub", cmd)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Start(ctx, "acme", "builder", cmd)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		h    spec.Handle
		want []string
	}{
		{"the project's launcher", hub, []string{tm.Name(), "open", hub.Key}},
		{"the other launcher", b, []string{ss.Name(), "open", b.Key}},
	} {
		got, ok := m.Open(c.h)
		if !ok || !reflect.DeepEqual(got.Argv, c.want) {
			t.Errorf("%s: Open = %v, %v, want %v", c.name, got.Argv, ok, c.want)
		}
	}
	for _, h := range []spec.Handle{
		{Launcher: claudebg.Name, Key: hub.Key, Version: spec.HandleVersion},
		{Launcher: "superset", Key: "ws-none", Version: spec.HandleVersion},
	} {
		if got, ok := m.Open(h); ok {
			t.Errorf("%s %s opens as %v", h.Launcher, h.Key, got.Argv)
		}
	}
	for _, l := range []spec.Launcher{&claudebg.Launcher{}} {
		if got, ok := l.Open(spec.Handle{Launcher: l.Name(), Key: "k", Version: spec.HandleVersion}); ok {
			t.Errorf("%s opens as %v, with no command to name", l.Name(), got.Argv)
		}
	}
}
