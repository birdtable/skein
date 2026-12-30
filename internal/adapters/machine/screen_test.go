package machine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// Output as ioreg prints it on macOS, names made up.
const (
	consoleLocked   = `+-o Root  <class IORegistryEntry, id 0x100000100, retain 32>` + "\n" + `    "IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=Yes,"kCGSSessionUserNameKey"="someone","CGSSessionScreenIsLocked"=Yes,"kCGSSessionUserIDKey"=501})` + "\n"
	consoleUnlocked = `    "IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=Yes,"kCGSSessionUserNameKey"="someone","kCGSSessionUserIDKey"=501})` + "\n"
	hidIdle         = `    | |     "HIDIdleTime" = 90000000000` + "\n"
)

// fakeRun answers each program and first argument with its output, and an
// error for anything it was not given.
func fakeRun(out map[string]string) run {
	return func(_ context.Context, program string, args ...string) ([]byte, error) {
		key := program + " " + args[0]
		if s, ok := out[key]; ok {
			return []byte(s), nil
		}
		return nil, errors.New(key + " failed")
	}
}

// The screen reads as the OS prints it: locked or not from the console users,
// and the idle time from the HID system in nanoseconds. Output that does not
// read, or a program that fails, is unread with why, never unlocked or idle
// (R5).
//
// What it costs when this fails: the GUI guard lets an agent type into a
// locked screen or under a person's hands, because a reading it never had
// looked like a free screen.
func TestScreenReadsTheLockAndTheIdleTime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	all := map[string]string{ioreg + " -n": consoleLocked, ioreg + " -c": hidIdle}
	s := screenOf(ctx, fakeRun(all))
	if s.Locked == nil || !*s.Locked || s.Idle == nil || *s.Idle != 90*time.Second || len(s.Unread) != 0 {
		t.Errorf("locked machine: %+v", s)
	}
	all[ioreg+" -n"] = consoleUnlocked
	if s = screenOf(ctx, fakeRun(all)); s.Locked == nil || *s.Locked || len(s.Unread) != 0 {
		t.Errorf("unlocked: %+v", s)
	}
	for name, out := range map[string]map[string]string{
		"no programs":    {},
		"nothing parses": {ioreg + " -n": "no users\n", ioreg + " -c": "\"HIDIdleTime\" = soon\n"},
	} {
		s := screenOf(ctx, fakeRun(out))
		if s.Locked != nil || s.Idle != nil || len(s.Unread) != 2 {
			t.Errorf("%s: want both unread, got %+v", name, s)
		}
		for _, what := range []string{"the lock", "the idle time"} {
			if !slices.ContainsFunc(s.Unread, func(u string) bool { return strings.HasPrefix(u, what+": ") }) {
				t.Errorf("%s: %q is not said: %q", name, what, s.Unread)
			}
		}
	}
	if s := Screen(ctx); len(s.Unread) != 2 || s.Locked != nil {
		t.Errorf("under go test the machine's own screen was read: %+v", s)
	}
}
