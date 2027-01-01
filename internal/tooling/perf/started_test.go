package perf

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// hooksOfATest is a hooks.json with each shape of entry a plugin has.
const hooksOfATest = `{"hooks": {
	"PreToolUse": [
		{"matcher": "^(Read|Edit)$", "hooks": [{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "PreToolUse"], "timeout": 5}]},
		{"matcher": "Bash", "hooks": [{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "PreToolUse", "gate"]}]}],
	"Stop": [{"hooks": [
		{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "Stop"]},
		{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "Stop", "wait"], "asyncRewake": true},
		{"type": "http", "url": "http://127.0.0.1:1/hook"}]}]}}`

// The started budget starts for an event the processes hooks.json names and
// no other: the entry whose matcher takes the tool, with its own program and
// arguments, each wait told from a hook the session waits for, and nothing
// for an entry the session asks over http.
//
// What it costs when this fails: the budget measures a command line no
// session runs, and a cheaper or dearer hook changes no figure.
func TestAnEventStartsWhatHooksJSONNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		event, tool string
		want        []string
	}{
		{"PreToolUse", "Read", []string{"acme/skein hook claude PreToolUse"}},
		{"PreToolUse", "Bash", []string{"acme/skein hook claude PreToolUse gate"}},
		{"PreToolUse", "Write", nil},
		{"Stop", "", []string{"acme/skein hook claude Stop", "acme/skein hook claude Stop wait beside"}},
		{"SessionStart", "", nil},
	} {
		entries, err := EntriesFor([]byte(hooksOfATest), c.event, c.tool)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range entries {
			line := e.Program + " " + strings.Join(e.Args, " ")
			if e.Async {
				line += " beside"
			}
			got = append(got, line)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s %s starts %q, want %q", c.event, c.tool, got, c.want)
		}
	}
	if _, err := EntriesFor([]byte("{"), "Stop", ""); err == nil {
		t.Error("a hooks.json that is not JSON starts nothing and says nothing")
	}
}

// The sum of everything skein runs is the sum of each part, and a part that
// was not read, or is not there, leaves it unread with that part's name.
//
// What it costs when this fails: a part that could not be read drops out of
// the sum, and the sum falls as if something had been saved (R5).
func TestASumWithAPartUnreadIsUnread(t *testing.T) {
	t.Parallel()
	figs := []Figure{
		{Name: SilentCPU, Of: "engine", Value: 4, Read: true},
		CPUFigure(StartedHooks, 90*time.Second, 10*time.Minute),
		{Name: SilentMemory, Of: "engine", Value: 60, Read: true},
		{Name: SilentMemory, Of: StartedWaits, Unread: "process 7: gone"},
	}
	if f := SumFigure(SilentCPU, StartedTogether, figs, "engine", StartedHooks); !f.Read || f.Value != 19 {
		t.Errorf("4 %% and 90 s of 10 minutes: %+v, want 19 %% of a core", f)
	}
	if f := SumFigure(SilentMemory, StartedTogether, figs, "engine", StartedWaits); f.Read || !strings.Contains(f.Unread, "waits: process 7: gone") {
		t.Errorf("a sum with an unread part: %+v", f)
	}
	if f := SumFigure(SilentCPU, StartedTogether, figs, "engine", "database"); f.Read || !strings.Contains(f.Unread, "database was not measured") {
		t.Errorf("a sum with a part missing: %+v", f)
	}
	if f := CPUFigure(StartedHooks, time.Second, 0); f.Read {
		t.Errorf("a window of no time: %+v", f)
	}
}

// A window's memory is the mean of its reads, and one read that failed
// leaves the figure unread, whichever read it was.
//
// What it costs when this fails: a failed read counts as 0 MB and pulls the
// mean down.
func TestAMeanWithAReadMissingIsUnread(t *testing.T) {
	t.Parallel()
	read := func(engine float64, waits Figure) []Figure {
		waits.Name, waits.Of = SilentMemory, StartedWaits
		return []Figure{{Name: SilentMemory, Of: "engine", Value: engine, Read: true}, waits}
	}
	got := MeanFigures([][]Figure{read(50, Figure{Value: 10, Read: true}), read(70, Figure{Unread: "refused"}), read(90, Figure{Value: 10, Read: true})})
	if !got[0].Read || got[0].Value != 70 {
		t.Errorf("50, 70 and 90 MB: %+v, want 70", got[0])
	}
	if got[1].Read || got[1].Value != 0 || got[1].Unread != "refused" {
		t.Errorf("a mean with a failed read: %+v, want it unread", got[1])
	}
	if MeanFigures(nil) != nil {
		t.Error("no read has a mean")
	}
}

// A made-up session's transcript is lines of JSON of about 37 KB a call, as
// real ones are, each with its session and its time, and one seed writes the
// same one again.
//
// What it costs when this fails: the started budget's transcripts are small,
// and an Engine that keeps every one it read costs nothing in it.
func TestATalkIsAsLargeAsARealOne(t *testing.T) {
	t.Parallel()
	write := func() string {
		var b strings.Builder
		k := NewTalk("s1", "/work", 7)
		for i := range 48 {
			if err := k.Call(&b, Epoch().Add(time.Duration(i)*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		return b.String()
	}
	got := write()
	if each := len(got) / 48; each < 30_000 || each > 45_000 {
		t.Errorf("a call takes %d bytes of the transcript, want about 37,000", each)
	}
	if got != write() {
		t.Error("one seed wrote two transcripts")
	}
	for l := range strings.Lines(got) {
		var line struct{ SessionID, Timestamp string }
		if err := json.Unmarshal([]byte(l), &line); err != nil || line.SessionID != "s1" || line.Timestamp == "" {
			t.Fatalf("a line with no session or no time (%v): %.200s", err, l)
		}
	}
}
