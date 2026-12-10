package process

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// bound is a fleet's database with the bindings it holds, and a put that
// waits for its ctx, as a writer held by a long job does.
type bound struct {
	decided
	mu    sync.Mutex
	held  map[string]spec.Binding
	taken chan struct{} // closed once the take-in's put is reached
	once  sync.Once
	easy  bool // a put is written, not held
}

func (b *bound) Binding(_ context.Context, _, agent string) (spec.Binding, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if v, ok := b.held[agent]; ok {
		return v, nil
	}
	return spec.Binding{}, spec.ErrNoBinding
}

func (b *bound) PutBinding(context.Context, spec.Binding) error { return nil }

func (b *bound) MoveBinding(context.Context, string, string, string) error { return nil }

func (b *bound) PutEvent(ctx context.Context, e spec.SpoolEvent, p []byte) error {
	if b.easy {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.events = append(b.events, e.ID)
		return nil
	}
	b.once.Do(func() { close(b.taken) })
	<-ctx.Done()
	return ctx.Err()
}

// plainFleet is an owned acme whose take-in has one unsent event to put,
// into a writer that does not answer, and whose decide reads agent's binding.
func plainFleet(t *testing.T, db *bound, read func(context.Context, spec.BindingRows)) *Fleets {
	t.Helper()
	fl := NewFleets(time.Now)
	fl.open = func(string) (FleetDatabase, error) { return db, nil }
	fl.has = func(string) (bool, error) { return true, nil }
	fl.takeFleet = func(_ string, put func(spec.SpoolEvent, []byte) error) error {
		return put(spec.SpoolEvent{ID: "e1", Project: "acme"}, nil)
	}
	fl.decide = func(ctx context.Context, _ spec.HookAsk, _ spec.Fleet, _ PutEvent, binds spec.BindingRows) (spec.HookAnswer, error) {
		read(ctx, binds)
		return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, nil
	}
	file := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fl.Own(spec.Fleet{Name: "acme", File: file}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fl.settle(t) }) // the background take-in ends before the test's folders and database go
	return fl
}

// A plain question whose agent's binding is read answers at once, though
// the fleet's writer is held by a long job and an unsent event waits for it:
// the answer takes in nothing.
//
// What it costs when this fails: every tool call of a busy fleet waits on
// the writer, and the hook refuses it as skein not being up.
func TestAPlainAnswerDoesNotWaitOnTheWriter(t *testing.T) {
	t.Parallel()
	db := &bound{decided: acmeDB(), held: map[string]spec.Binding{"hub": {Agent: "hub"}}, taken: make(chan struct{})}
	fl := plainFleet(t, db, func(ctx context.Context, b spec.BindingRows) {
		if _, err := b.Binding(ctx, "acme", "hub"); err != nil {
			t.Errorf("binding: %v", err)
		}
	})
	began := time.Now()
	_, err := fl.Decide(t.Context(), spec.HookAsk{ID: "q1", Event: "PreToolUse", Caller: spec.HookCaller{Project: "acme"}, By: began.Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 300*time.Millisecond {
		t.Errorf("the answer took %s against a held writer, want it ready at once", took)
	}
}

// A binding the rows do not hold is looked for in what is unsent, and that
// wait ends at the ask's own deadline, not the take-in's.
//
// What it costs when this fails: an answer outlives the hook that asked it.
func TestAPlainAnswersWaitForABindingEndsAtItsDeadline(t *testing.T) {
	t.Parallel()
	db := &bound{decided: acmeDB(), held: map[string]spec.Binding{}, taken: make(chan struct{})}
	fl := plainFleet(t, db, func(ctx context.Context, b spec.BindingRows) {
		if _, err := b.Binding(ctx, "acme", "hub"); err == nil {
			t.Error("a binding no row holds was read")
		}
	})
	began := time.Now()
	by := began.Add(300 * time.Millisecond)
	if _, err := fl.Decide(t.Context(), spec.HookAsk{ID: "q2", Event: "PreToolUse", Caller: spec.HookCaller{Project: "acme"}, By: by}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 800*time.Millisecond {
		t.Errorf("the answer took %s, want it ended at its deadline, 300ms", took)
	}
}

// acmeDB is acme's decisions with nothing in them yet.
func acmeDB() decided { return decided{o: &opened{}, name: "acme"} }

// settle waits until no background take-in pass of f runs, so nothing of
// the test is read or written by one still going.
func (f *Fleets) settle(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); runtime.Gosched() {
		f.soonMu.Lock()
		n := len(f.soon)
		f.soonMu.Unlock()
		if n == 0 {
			return
		}
	}
	t.Error("a background take-in pass is still running")
}
