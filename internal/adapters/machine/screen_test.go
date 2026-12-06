package machine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// Output as ioreg and lsappinfo print it on macOS, names made up.
const (
	consoleLocked   = `+-o Root  <class IORegistryEntry, id 0x100000100, retain 32>` + "\n" + `    "IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=Yes,"kCGSSessionUserNameKey"="someone","CGSSessionScreenIsLocked"=Yes,"kCGSSessionUserIDKey"=501})` + "\n"
	consoleUnlocked = `    "IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=Yes,"kCGSSessionUserNameKey"="someone","kCGSSessionUserIDKey"=501})` + "\n"
	hidIdle         = `    | |     "HIDIdleTime" = 90000000000` + "\n"
	frontASN        = "ASN:0x0-0x2002:\n"
	frontInfo       = `"Notes" ASN:0x0-0x2002: (in front)` + "\n" + `    bundleID="com.example.notes"` + "\n"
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

// #3592: the screen reads as the OS prints it: locked or not from the
// console users, the idle time from the HID system in nanoseconds, and the
// app in front only when asked. Output that does not read, or a program that
// fails, is unread with why, never unlocked or idle (R5).
//
// What it costs when this fails: the GUI guard lets an agent type into a
// locked screen or under a person's hands, because a reading it never had
// looked like a free screen.
func TestScreenReadsTheLockTheIdleTimeAndTheFrontApp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	all := map[string]string{"ioreg -n": consoleLocked, "ioreg -c": hidIdle, "lsappinfo front": frontASN, "lsappinfo info": frontInfo}
	s := screenOf(ctx, true, fakeRun(all))
	if s.Locked == nil || !*s.Locked || s.Idle == nil || *s.Idle != 90*time.Second || s.Front != "Notes" || len(s.Unread) != 0 {
		t.Errorf("locked machine: %+v", s)
	}
	all["ioreg -n"] = consoleUnlocked
	if s = screenOf(ctx, false, fakeRun(all)); s.Locked == nil || *s.Locked || s.Front != "" || len(s.Unread) != 0 {
		t.Errorf("unlocked, front not asked: %+v", s)
	}
	if got, _ := parseFront([]byte(`"LSDisplayName"="Mail"`)); got != "Mail" {
		t.Errorf("display name: %q", got)
	}
	for name, out := range map[string]map[string]string{
		"no programs":    {},
		"nothing parses": {"ioreg -n": "no users\n", "ioreg -c": "\"HIDIdleTime\" = soon\n", "lsappinfo front": "", "lsappinfo info": "nothing\n"},
	} {
		s := screenOf(ctx, true, fakeRun(out))
		if s.Locked != nil || s.Idle != nil || s.Front != "" || len(s.Unread) != 3 {
			t.Errorf("%s: want all three unread, got %+v", name, s)
		}
		for _, what := range []string{"the lock", "the idle time", "the app in front"} {
			if !slices.ContainsFunc(s.Unread, func(u string) bool { return strings.HasPrefix(u, what+": ") }) {
				t.Errorf("%s: %q is not said: %q", name, what, s.Unread)
			}
		}
	}
	if s := Screen(ctx, true); len(s.Unread) != 3 || s.Locked != nil {
		t.Errorf("under go test the machine's own screen was read: %+v", s)
	}
}
