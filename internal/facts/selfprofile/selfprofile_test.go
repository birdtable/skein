package selfprofile

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// serving runs Serve over state until the test ends, looking often.
func serving(t *testing.T, state string) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); Serve(ctx, state, 5*time.Millisecond, nil, t.Logf) }()
	t.Cleanup(func() { stop(); <-ended })
}

// An Engine that runs writes the profile it is asked for, whole, and takes
// the ask away. The files hold neither a rule the process has in memory nor
// the state folder's path.
//
// What it costs when this fails: a person asks a busy Engine what it does and
// is given no answer, or half of one that reads as whole.
func TestAnAskedProfileIsWrittenWhole(t *testing.T) { //nolint:paralleltest // the CPU profile is the process's one
	const folder = "acme-state"
	state := filepath.Join(isolate.TempDir(t), folder)
	rules := make([]string, 0, 1<<16) // enough of them to be sampled
	for i := range cap(rules) {
		rules = append(rules, fmt.Sprintf("Bash(tool-%d push *)", i))
	}
	serving(t, state)

	dir, err := Ask(state, Least, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := Wait(t.Context(), state, dir, Least); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{CPU, Before, After, Heap} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Error(err)
			continue
		}
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Errorf("%s is no profile: %v", name, err)
			continue
		}
		held, err := io.ReadAll(z)
		if err != nil || len(held) == 0 {
			t.Errorf("%s holds %d bytes: %v", name, len(held), err)
		}
		for _, private := range []string{"Bash(tool-", folder} {
			if bytes.Contains(held, []byte(private)) {
				t.Errorf("%s holds %q", name, private)
			}
		}
	}
	if _, err := os.Stat(askOf(state, filepath.Base(dir))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the ask is still there: %v", err)
	}
	runtime.KeepAlive(rules)
}

// While one profile is written, a second ask is refused with the reason, and
// the first is whole all the same.
//
// What it costs when this fails: whoever asks second waits, and reads only
// that the Engine did not take it, as if it were down.
func TestASecondProfileAtOnceIsRefusedWithTheReason(t *testing.T) { //nolint:paralleltest // the CPU profile is the process's one
	state := isolate.TempDir(t)
	serving(t, state)
	first, err := Ask(state, 2*Least, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, err := os.Stat(filepath.Join(first, CPU)); err != nil; _, err = os.Stat(filepath.Join(first, CPU)) {
		if t.Context().Err() != nil {
			t.Fatal("the first was not begun")
		}
		<-time.After(5 * time.Millisecond)
	}
	second, err := Ask(state, Least, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := Wait(t.Context(), state, second, Least); !errors.Is(err, ErrBusy) || !strings.Contains(err.Error(), first) {
		t.Errorf("the second: %v, want ErrBusy naming %s", err, first)
	}
	if _, err := os.Stat(filepath.Join(first, doneFile)); err == nil {
		t.Error("the second was answered only once the first was whole")
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refused ask left its folder: %v", err)
	}
	if err := Wait(t.Context(), state, first, 2*Least); err != nil {
		t.Errorf("the first: %v", err)
	}
}

// Two asks found at one look are one profile and one refusal.
func TestOfTwoAsksAtOnceTheOlderIsWritten(t *testing.T) { //nolint:paralleltest // the CPU profile is the process's one
	state := isolate.TempDir(t)
	now := time.Now()
	older, err := Ask(state, Least, now.Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	newer, err := Ask(state, Least, now)
	if err != nil {
		t.Fatal(err)
	}
	serving(t, state)
	if err := Wait(t.Context(), state, newer, Least); !errors.Is(err, ErrBusy) {
		t.Errorf("the newer: %v, want ErrBusy", err)
	}
	if err := Wait(t.Context(), state, older, Least); err != nil {
		t.Errorf("the older: %v", err)
	}
}

// What went wrong in the Engine is what the person is told.
func TestAProfileThatFailedSaysWhy(t *testing.T) { //nolint:paralleltest // the CPU profile is the process's one
	state := isolate.TempDir(t)
	dir := filepath.Join(state, "p")
	ctx, stop := context.WithCancel(t.Context())
	stop() // the Engine ends half way
	if err := write(ctx, dir, Most, nil, func() {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("write: %v", err)
	}
	if err := Wait(t.Context(), state, dir, Most); err == nil || err.Error() != context.Canceled.Error() {
		t.Errorf("Wait: %v, want what the Engine wrote", err)
	}
}

// An ask is good for a short while, names its own folder alone and stays in
// its bounds, so one left by a command that gave up profiles nothing later.
func TestWhichAsksAreTaken(t *testing.T) {
	t.Parallel()
	now := time.Now()
	name := now.UTC().Format(stamp)
	for what, c := range map[string]struct {
		a    ask
		want bool
	}{
		"fresh":                {ask{Name: name, At: now, Span: Least}, true},
		"left behind":          {ask{Name: name, At: now.Add(-2 * TakenIn), Span: Least}, false},
		"of a time to come":    {ask{Name: name, At: now.Add(2 * TakenIn), Span: Least}, false},
		"out of its folder":    {ask{Name: "../" + name, At: now, Span: Least}, false},
		"longer than the most": {ask{Name: name, At: now, Span: Most + 1}, false},
	} {
		state := isolate.TempDir(t)
		file := askOf(state, name)
		if err := put(file, c.a); err != nil {
			t.Fatal(err)
		}
		if ok := len(take(state, now, t.Logf)) == 1; ok != c.want {
			t.Errorf("%s: taken %t, want %t", what, ok, c.want)
		}
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the ask is still there: %v", what, err)
		}
	}
}

func TestOnlyOldProfilesAreRemoved(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var names []string
	for i := range Kept + 2 {
		names = append(names, at.Add(time.Duration(i)*time.Hour).Format(stamp))
	}
	for _, n := range append([]string{"0-mine"}, names...) {
		if err := put(filepath.Join(dir, n, CPU), "a profile"); err != nil {
			t.Fatal(err)
		}
	}
	if err := put(filepath.Join(dir, at.Add(time.Minute).Format(stamp), doneFile), done{Refused: "and never read"}); err != nil {
		t.Fatal(err)
	}
	if err := prune(dir, at.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != Kept+1 || left[0].Name() != "0-mine" || left[1].Name() != names[2] {
		t.Errorf("left: %v", left)
	}
}

// An Engine whose folder is watched takes an ask when it is told, and looks
// for one it was not told of before the ask runs out.
//
// What it costs when this fails: a quiet Engine wakes each second to look for
// an ask nobody made, or says it is down when asked for a profile.
func TestAnAskIsTakenWhenItIsTold(t *testing.T) { //nolint:paralleltest // the CPU profile is the process's one
	state := isolate.TempDir(t)
	if Told >= TakenIn {
		t.Errorf("an ask that was not told waits %s and runs out after %s", Told, TakenIn)
	}
	moved, watched := make(chan struct{}), make(chan string, 1)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		Serve(ctx, state, time.Hour, func(dir string) <-chan struct{} {
			select {
			case watched <- dir:
			default:
			}
			return moved
		}, t.Logf)
	}()
	defer func() { stop(); <-ended }()
	if dir := <-watched; dir != home(state) {
		t.Fatalf("watches %s, want %s", dir, home(state))
	}
	dir, err := Ask(state, Least, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case moved <- struct{}{}:
	case <-time.After(20 * time.Second): // the look before it found the ask, and writes it
	}
	if err := Wait(t.Context(), state, dir, Least); err != nil {
		t.Fatal(err)
	}
}
