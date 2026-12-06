package spec

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
)

// The registry wire() fills holds each launcher's factory
// and Runner by name, and the job host. A name registered twice is
// refused, so is the job host twice, and a name nothing registered answers
// ErrNotRegistered, never a nil launcher; its Runner refuses.
//
// What it costs when this fails: a second registration of tmux replaces
// the first unseen, or skein.toml's typo of a launcher reads as a nil one
// and the start panics.
func TestLaunchersRegistry(t *testing.T) {
	var l Launchers
	ran := ""
	tmux := func(_ context.Context, argv []string) ([]byte, error) { ran = argv[0]; return nil, nil }
	f := func(LauncherOptions) Launcher { return nil }
	if err := l.Add("tmux", f, tmux); err != nil {
		t.Fatal(err)
	}
	if err := l.Add("claude", f, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.Add("tmux", f, tmux); err == nil {
		t.Error("tmux was registered twice")
	}
	if err := l.Add("", f, nil); err == nil {
		t.Error("a launcher with no name was registered")
	}
	if err := l.Add("superset", nil, nil); err == nil {
		t.Error("a launcher with no factory was registered")
	}
	if got := l.Names(); !slices.Equal(got, []string{"claude", "tmux"}) {
		t.Errorf("names: %v", got)
	}
	if got, err := l.Factory("tmux"); err != nil || got == nil {
		t.Errorf("tmux's factory: %v", err)
	}
	if got, err := l.Factory("tmx"); !errors.Is(err, ErrNotRegistered) || got != nil {
		t.Errorf("a name nothing registered: %v %v", got, err)
	}
	if _, _ = l.Runner("tmux")(context.Background(), []string{"tmux", "ls"}); ran != "tmux" {
		t.Error("tmux's runner is not the one registered")
	}
	for _, name := range []string{"claude", "tmx"} {
		if _, err := l.Runner(name)(context.Background(), []string{"x"}); !errors.Is(err, ErrNotRun) {
			t.Errorf("%s's runner: %v, want a refusal", name, err)
		}
	}

	if _, err := l.Job(); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("no job host: %v", err)
	}
	host := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) { return 7, nil }
	if err := l.SetJobHost(host); err != nil {
		t.Fatal(err)
	}
	if err := l.SetJobHost(host); err == nil {
		t.Error("the job host was registered twice")
	}
	if h, err := l.Job(); err != nil {
		t.Fatal(err)
	} else if code, _ := h(context.Background(), io.Discard, []string{"true"}); code != 7 {
		t.Errorf("the job host is not the one registered: %d", code)
	}
}

// HoldJob runs the registered host's command and hands back its
// status; with no host registered it refuses with ErrNotRegistered and
// runs nothing.
//
// What it costs when this fails: skein job with no host wired reads as a
// command that ran, or panics on a nil host.
func TestHoldJobWithNothingRegisteredIsRefused(t *testing.T) {
	var l Launchers
	code, err := l.HoldJob(context.Background(), io.Discard, []string{"npm", "test"})
	if code != 1 || !errors.Is(err, ErrNotRegistered) || err.Error() != "the job host: not registered" {
		t.Errorf("with nothing registered: %d, %v", code, err)
	}
	var ran []string
	if err := l.SetJobHost(func(_ context.Context, _ io.Writer, argv []string, _ ...func(string) error) (int, error) {
		ran = argv
		return 3, nil
	}); err != nil {
		t.Fatal(err)
	}
	if code, err := l.HoldJob(context.Background(), io.Discard, []string{"npm", "test"}); code != 3 || err != nil || !slices.Equal(ran, []string{"npm", "test"}) {
		t.Errorf("with a host: %d, %v, ran %v", code, err, ran)
	}
}
