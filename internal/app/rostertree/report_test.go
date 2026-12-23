package rostertree

import (
	"strings"
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// [report] unset flags an agent at 3 restarts and 3 failed turns; each key
// set is read, 0 flagging nothing; and a count below 0 is refused, naming
// the key.
//
// What it costs when this fails: the morning report flags by a count the
// roster did not set, or a typo'd flag goes unnoticed until a night it
// should have caught.
func TestReportFlagsDefaultsAndTheirCheck(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder))
	if err != nil {
		t.Fatal(err)
	}
	if r, ft := f.ReportFlags(); r != domainroster.DefaultRestartsFlag || ft != domainroster.DefaultFailedTurnsFlag || domainroster.DefaultRestartsFlag != 3 || domainroster.DefaultFailedTurnsFlag != 3 {
		t.Errorf("unset: %d, %d", r, ft)
	}
	f, err = ParseRoster("skein.toml", []byte(base+"[report]\nrestarts_flag = 5\nfailed_turns_flag = 0\n"+builder))
	if err != nil {
		t.Fatal(err)
	}
	if r, ft := f.ReportFlags(); r != 5 || ft != 0 {
		t.Errorf("set: %d, %d", r, ft)
	}
	for _, c := range []struct{ table, want string }{
		{"restarts_flag = -1", "[report] restarts_flag -1 is below 0"},
		{"failed_turns_flag = -2", "[report] failed_turns_flag -2 is below 0"},
	} {
		if _, err := ParseRoster("skein.toml", []byte(base+"[report]\n"+c.table+"\n"+builder)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.table, err)
		}
	}
}

// A roster that sets no [report] wake_within counts a note delivered within
// a minute of a session's start as the wake that started it; one that sets
// it counts that long; a value that is not a time, never, or past the most,
// 10m, is refused, so skein fleet check says so.
//
// What it costs when this fails: the morning report's wakes come from a
// threshold nobody can set, or from one that counts a note to a session long
// at work as its wake.
func TestReportWakeWithinDefaultsToAMinute(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		within string
		want   time.Duration
	}{{"", time.Minute}, {"90s", 90 * time.Second}} {
		src := base + builder
		if c.within != "" {
			src = base + "[report]\nwake_within = \"" + c.within + "\"\n" + builder
		}
		f, err := ParseRoster("skein.toml", []byte(src))
		if err != nil {
			t.Fatalf("%q: %v", c.within, err)
		}
		if got := f.WakeWithin(); got != c.want {
			t.Errorf("[report] wake_within %q: %v, want %v", c.within, got, c.want)
		}
	}
	for _, bad := range []string{"soon", "never", "11m"} {
		if _, err := ParseRoster("skein.toml", []byte(base+"[report]\nwake_within = \""+bad+"\"\n"+builder)); err == nil || !strings.Contains(err.Error(), "[report] wake_within \""+bad+"\" is not a time like 1m or 90s, at most 10m0s") {
			t.Errorf("a wake_within of %q: %v", bad, err)
		}
	}
}

// [report] note_held_after and night_min default to 15 minutes and 8 hours,
// read when set, never meaning any span for the night; a value that is not
// a time is refused, naming the key.
//
// What it costs when this fails: the night's verdict judges by a limit the
// roster did not set, or a typo'd one passes until the night it should have
// failed.
func TestReportNightSettingsDefaultAndTheirCheck(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder))
	if err != nil {
		t.Fatal(err)
	}
	if f.NoteHeldAfter() != 15*time.Minute || f.NightMin() != 8*time.Hour {
		t.Errorf("unset: %v, %v", f.NoteHeldAfter(), f.NightMin())
	}
	f, err = ParseRoster("skein.toml", []byte(base+"[report]\nnote_held_after = \"5m\"\nnight_min = \"never\"\n"+builder))
	if err != nil {
		t.Fatal(err)
	}
	if f.NoteHeldAfter() != 5*time.Minute || f.NightMin() != 0 {
		t.Errorf("set: %v, %v", f.NoteHeldAfter(), f.NightMin())
	}
	for _, c := range []struct{ table, want string }{
		{`note_held_after = "soon"`, `[report] note_held_after "soon" is not a time above 0`},
		{`night_min = "long"`, `[report] night_min "long" is not a time like 8h, or never`},
	} {
		if _, err := ParseRoster("skein.toml", []byte(base+"[report]\n"+c.table+"\n"+builder)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.table, err)
		}
	}
}
