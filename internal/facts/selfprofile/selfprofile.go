// Package selfprofile is the Engine's profile of itself, written when it is
// asked: what it spent its CPU on over a while, and what it allocated.
// The ask is a file in the Engine's folder and so is the answer, so the
// socket's messages stay as they are and an Engine is asked without a
// restart.
//
//  1. Ask writes profile-ask-<name>.json, naming the profile and its length.
//  2. Serve, in the Engine, takes the ask, makes profiles/<name>, and writes
//     cpu.pprof, allocs-before.pprof, allocs-after.pprof and heap.pprof there.
//     It writes one at a time: another ask that comes before that one is
//     whole is refused, with the reason.
//  3. It writes done.json last, with what went wrong or why it refused, and
//     Wait returns.
//
// The files hold function names, source lines, sizes, counts and times, and
// one path, the Engine's own program: no rule, prompt, message, config text
// or credential, and no folder of a fleet. The folder is the account's alone
// (0700, its files 0600).
package selfprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"time"

	filewrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The files of a profile.
const (
	CPU    = "cpu.pprof"
	Before = "allocs-before.pprof"
	After  = "allocs-after.pprof"
	Heap   = "heap.pprof"

	askPrefix = "profile-ask-"
	askSuffix = ".json"
	doneFile  = "done.json"
	folder    = "profiles"
	stamp     = "20060102T150405.000000000Z"
)

const (
	// Least is the shortest a profile runs.
	Least = time.Second
	// Most is the longest.
	Most = time.Minute
	// Kept is how many profiles stay in the folder, the newest.
	Kept = 5
	// Every is how often the Engine looks for an ask, one that runs a
	// profile too.
	Every = time.Second
	// Told is how often it looks where an ask is told by the system's own
	// notice: one that was lost is still taken within TakenIn.
	Told = 5 * time.Second
	// TakenIn is how long an ask waits to be taken: one older is dropped.
	TakenIn = 10 * time.Second
	// over is how long past its span a profile may take to be written.
	over = 30 * time.Second
)

// ErrNotTaken is an ask no Engine took: it is down, or older than this verb.
var ErrNotTaken = errors.New("the Engine did not take the ask: it is down, or an older skein's")

// ErrBusy is an ask the Engine refused, as it writes another profile. What
// Wait returns says which and until when.
var ErrBusy = errors.New("the Engine writes one profile at a time")

type ask struct {
	Name string        `json:"name"`
	At   time.Time     `json:"at"`
	Span time.Duration `json:"span_ns"`
}

// done is the last file of a profile's folder: what went wrong, and why the
// Engine refused the ask, both empty for a whole profile.
type done struct {
	Error   string `json:"error,omitempty"`
	Refused string `json:"refused,omitempty"`
}

// Bounds says why span is no length of a profile, nil where it is one.
func Bounds(span time.Duration) error {
	if span < Least || span > Most {
		return fmt.Errorf("a profile runs from %s to %s, not %s", Least, Most, span)
	}
	return nil
}

func home(state string) string { return filepath.Join(state, spec.EngineSocketFolder) }

func askOf(state, name string) string { return filepath.Join(home(state), askPrefix+name+askSuffix) }

func folderOf(state, name string) string { return filepath.Join(home(state), folder, name) }

// Ask asks the Engine of state for a profile over span, and is the folder it
// will be in.
func Ask(state string, span time.Duration, now time.Time) (string, error) {
	if err := Bounds(span); err != nil {
		return "", err
	}
	a := ask{Name: now.UTC().Format(stamp), At: now.UTC(), Span: span}
	if err := put(askOf(state, a.Name), a); err != nil {
		return "", fmt.Errorf("the ask for a profile: %w", err)
	}
	return folderOf(state, a.Name), nil
}

// Wait returns once the profile in dir, asked for over span, is written. An
// ask not taken within TakenIn is taken back, and is ErrNotTaken; one refused
// is ErrBusy with the reason, and leaves no folder.
func Wait(ctx context.Context, state, dir string, span time.Duration) error {
	look := time.NewTicker(100 * time.Millisecond)
	defer look.Stop()
	begun := time.Now()
	for {
		b, err := os.ReadFile(filepath.Join(dir, doneFile)) //nolint:gosec // the folder Ask named
		if err == nil {
			var d done
			if err := json.Unmarshal(b, &d); err != nil {
				return fmt.Errorf("the profile's last file: %w", err)
			}
			switch {
			case d.Refused != "":
				return errors.Join(fmt.Errorf("%w: %s", ErrBusy, d.Refused), os.RemoveAll(dir))
			case d.Error != "":
				return errors.New(d.Error)
			}
			return nil
		}
		waited := time.Since(begun)
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) && waited > TakenIn {
			return errors.Join(ErrNotTaken, takeBack(state, filepath.Base(dir)))
		}
		if waited > TakenIn+span+over {
			return fmt.Errorf("the Engine began the profile and did not end it in %s", TakenIn+span+over)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-look.C:
		}
	}
}

// takeBack removes the ask named name.
func takeBack(state, name string) error {
	if err := os.Remove(askOf(state, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Serve writes each profile asked for in state until ctx ends, and says each.
// It writes one at a time, and refuses the others. It looks for an ask every
// so often, or, where told watches a folder by the system's notice, as soon as
// one is put there and every Told; nil, or a nil channel, is no notice.
func Serve(ctx context.Context, state string, every time.Duration, told func(dir string) <-chan struct{}, say func(format string, a ...any)) {
	for {
		var moved <-chan struct{}
		next := every
		if told != nil { // before the look, so an ask put there after it is told
			if moved = told(home(state)); moved != nil {
				next = max(every, Told)
			}
		}
		asks := take(state, time.Now(), say)
		if len(asks) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-moved:
			case <-time.After(next):
			}
			continue
		}
		a := asks[0]
		dir := folderOf(state, a.Name)
		busy := fmt.Sprintf("the one asked for at %s is written until about %s, to %s: read that one, or ask again then",
			a.At.Local().Format(time.TimeOnly), time.Now().Add(a.Span).Format(time.TimeOnly), dir)
		refuse(state, asks[1:], busy, say)
		say("writes a profile of itself over %s to %s, as asked", a.Span, dir)
		look := time.NewTicker(every)
		err := write(ctx, dir, a.Span, look.C, func() { refuse(state, take(state, time.Now(), say), busy, say) })
		look.Stop()
		if err != nil {
			say("the profile in %s is not whole: %v", dir, err)
		}
		if err := prune(filepath.Dir(dir), time.Now()); err != nil {
			say("old profiles were not removed: %v", err)
		}
	}
}

// refuse answers each of asks with why.
func refuse(state string, asks []ask, why string, say func(format string, a ...any)) {
	for _, a := range asks {
		if err := put(filepath.Join(folderOf(state, a.Name), doneFile), done{Refused: why}); err != nil {
			say("an ask for a profile was refused and could not be told: %v", err)
		}
	}
}

// take is the asks that wait in state, oldest first, each removed. One that
// is too old, of a time to come, or not an ask is removed and dropped.
func take(state string, now time.Time, say func(format string, a ...any)) []ask {
	files, err := filepath.Glob(filepath.Join(home(state), askPrefix+"*"+askSuffix)) // by name, so by time
	if err != nil {
		return nil
	}
	var asks []ask
	for _, file := range files {
		a, err := asked(file)
		if gone := os.Remove(file); gone != nil { // left there, it would be taken again
			continue
		}
		if err != nil {
			say("an ask for a profile was dropped: %v", err)
			continue
		}
		if ago := now.Sub(a.At); ago >= -TakenIn && ago <= TakenIn {
			asks = append(asks, a)
		}
	}
	return asks
}

// asked reads the ask in file, whose name is a time's stamp and nothing else,
// so it names no folder but its own.
func asked(file string) (ask, error) {
	b, err := os.ReadFile(file) //nolint:gosec // an ask, in skein's own state folder
	if err != nil {
		return ask{}, err
	}
	var a ask
	if err := json.Unmarshal(b, &a); err != nil {
		return ask{}, err
	}
	if !named(a.Name) {
		return ask{}, errors.New("its name is no time")
	}
	return a, Bounds(a.Span)
}

func named(name string) bool {
	at, err := time.Parse(stamp, name)
	return err == nil && at.Format(stamp) == name
}

// write writes the profile over span into dir, done.json last whatever went
// wrong, and calls others at each look meanwhile.
func write(ctx context.Context, dir string, span time.Duration, look <-chan time.Time, others func()) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	err := measure(ctx, dir, span, look, others)
	others() // one that came after the last look is refused, not begun behind this one
	var d done
	if err != nil {
		d.Error = err.Error()
	}
	return errors.Join(err, put(filepath.Join(dir, doneFile), d))
}

// measure collects the garbage before each reading of the allocations: the
// runtime counts them as of the last collection. Neither is in the CPU's.
func measure(ctx context.Context, dir string, span time.Duration, look <-chan time.Time, others func()) error {
	runtime.GC()
	if err := lookup(dir, Before, "allocs"); err != nil {
		return err
	}
	if err := cpu(ctx, filepath.Join(dir, CPU), span, look, others); err != nil {
		return err
	}
	runtime.GC()
	return errors.Join(lookup(dir, After, "allocs"), lookup(dir, Heap, "heap"))
}

func cpu(ctx context.Context, file string, span time.Duration, look <-chan time.Time, others func()) error {
	f, err := create(file)
	if err != nil {
		return err
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		return errors.Join(err, f.Close())
	}
	for ended := time.After(span); ended != nil; {
		select {
		case <-ctx.Done():
			ended = nil
		case <-ended:
			ended = nil
		case <-look:
			others()
		}
	}
	pprof.StopCPUProfile()
	return errors.Join(ctx.Err(), f.Close())
}

func lookup(dir, file, profile string) error {
	f, err := create(filepath.Join(dir, file))
	if err != nil {
		return err
	}
	return errors.Join(pprof.Lookup(profile).WriteTo(f, 0), f.Close())
}

func create(file string) (*os.File, error) {
	return os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // in the profile's folder, which named holds to a time's stamp
}

func put(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return filewrite.File(file, append(b, '\n'), filewrite.Mode(0o600))
}

// prune removes all but the newest Kept profiles in dir, and the folder of an
// ask that was refused and that nobody read, and nothing there that is not
// named as one.
func prune(dir string, now time.Time) error {
	all, err := os.ReadDir(dir) // by name, so by time
	if err != nil {
		return err
	}
	var errs []error
	var whole []string
	for _, e := range all {
		if !e.IsDir() || !named(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(path, CPU)); err == nil {
			whole = append(whole, path)
		} else if at, _ := time.Parse(stamp, e.Name()); now.Sub(at) > Most { //nolint:errcheck // named parsed it
			errs = append(errs, os.RemoveAll(path))
		}
	}
	for _, path := range whole[:max(0, len(whole)-Kept)] {
		errs = append(errs, os.RemoveAll(path))
	}
	return errors.Join(errs...)
}
