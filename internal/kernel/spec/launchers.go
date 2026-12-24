package spec

// The launchers a build knows: each launcher's factory and
// the Runner it runs with, by the name skein.toml gives, and the heavy-job
// host. cmd/skein's wire() fills Wired, the one place that names the
// adapters, so a launcher in its own adapter package is registered
// there and package launcher only reads what was registered.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
)

// A JobHost runs a heavy job's command, argv, handing it none of the
// caller's descriptors beyond its stdio, giving each record its
// tree's id as text, which a stop from another process ends it by,
// and returns its exit status once the tree is ended (skein job); its
// own lines go to w.
type JobHost func(ctx context.Context, w io.Writer, argv []string, record ...func(tree string) error) (int, error)

type lettingLeaveKey struct{}

// LettingLeave is ctx for a JobHost whose run lets a program of it leave the
// run's Windows job by asking to, as a detached run does: what left is past
// the run's end and its stop. It changes nothing on any other system.
func LettingLeave(ctx context.Context) context.Context {
	return context.WithValue(ctx, lettingLeaveKey{}, true)
}

// LetsLeave is whether ctx is LettingLeave's.
func LetsLeave(ctx context.Context) bool {
	lets, ok := ctx.Value(lettingLeaveKey{}).(bool)
	return ok && lets
}

// ErrNotRegistered is a name, or the job host, nothing registered.
var ErrNotRegistered = errors.New("not registered")

// Launchers is a build's launchers and its job host, and what arms a
// clone's hooks. The zero value is empty and ready; a name is registered
// once.
type Launchers struct {
	mu        sync.Mutex
	factories map[string]LauncherFactory
	runners   map[string]Runner
	job       JobHost
	signals   SignalBlock            // signalblock.go
	runtimes  map[string]RuntimeCaps // runtime_caps.go
	armer     HookArmer              // hooks.go
	hookReads HookReads              // hooks.go
	forgeCLI  ForgeCLI               // forgecall.go
}

// Wired is the build's own, which cmd/skein's wire() fills.
var Wired = new(Launchers)

// Add registers the launcher called name, made by f and running its
// commands through run (nil is Refuse). A name registered twice, or none,
// is refused.
func (l *Launchers) Add(name string, f LauncherFactory, run Runner) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case name == "" || f == nil:
		return errors.New("a launcher is registered with a name and a factory")
	case l.factories[name] != nil:
		return fmt.Errorf("the launcher %q is registered twice", name)
	}
	if l.factories == nil {
		l.factories, l.runners = map[string]LauncherFactory{}, map[string]Runner{}
	}
	l.factories[name] = f
	if run != nil {
		l.runners[name] = run
	}
	return nil
}

// Factory is the factory of the launcher called name, or ErrNotRegistered:
// never a nil launcher.
func (l *Launchers) Factory(name string) (LauncherFactory, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f := l.factories[name]; f != nil {
		return f, nil
	}
	return nil, fmt.Errorf("the launcher %q: %w", name, ErrNotRegistered)
}

// Names are the registered launchers' names, in order.
func (l *Launchers) Names() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, 0, len(l.factories))
	for n := range l.factories {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Runner is the Runner the launcher called name runs with: Refuse for one
// registered without a Runner, and for a name nothing registered.
func (l *Launchers) Runner(name string) Runner {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.runners[name]; r != nil {
		return r
	}
	return Refuse
}

// SetJobHost registers the heavy-job host, once.
func (l *Launchers) SetJobHost(h JobHost) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := registerable("job host", h == nil, l.job != nil); err != nil {
		return err
	}
	l.job = h
	return nil
}

// HoldJob runs a heavy job's command, argv, through the registered job
// host and returns its exit status; the host's own lines go to w. With no host
// registered it is 1 and ErrNotRegistered, and nothing runs.
func (l *Launchers) HoldJob(ctx context.Context, w io.Writer, argv []string, record ...func(tree string) error) (int, error) {
	host, err := l.Job()
	if err != nil {
		return 1, err
	}
	return host(ctx, w, argv, record...)
}

// Job is the heavy-job host, or ErrNotRegistered.
func (l *Launchers) Job() (JobHost, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.job == nil {
		return nil, fmt.Errorf("the job host: %w", ErrNotRegistered)
	}
	return l.job, nil
}
