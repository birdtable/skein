package event

import (
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"
)

// moment is the time the events here are stamped with.
func moment() time.Time { return time.Date(2026, 10, 21, 8, 14, 3, 0, time.UTC) }

// An event too large for a line keeps its keys and loses only its long
// strings' ends; one that cannot fit is refused.
func TestALargeEventIsCutToALine(t *testing.T) {
	t.Parallel()
	at := moment()
	big := strings.Repeat("é", 20_000)
	b, err := Encode(Event{V: 1, ID: "x", TS: at, Machine: "box", Project: "acme", Kind: MessageSent, Src: "hook", Data: map[string]any{"text": big, "to": "hub"}})
	if err != nil || len(b) > MaxLine || !strings.Contains(string(b), `"to":"hub"`) || !strings.Contains(string(b), "[cut]") {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
	e, err := Parse(b)
	if err != nil || e.Str("to") != "hub" || e.Str("nope") != "" {
		t.Errorf("%+v %v", e, err)
	}
	many := map[string]any{}
	for i := range 2000 {
		many[strings.Repeat("k", 10)+string(rune('a'+i%26))+strings.Repeat("z", i%50)+NewID(at)] = 1
	}
	if _, err := Encode(Event{V: 1, Kind: "x", TS: at, Data: many}); err == nil {
		t.Error("an event of 2,000 keys was written as one line")
	}
	if _, err := Parse([]byte(`{"v":1}`)); err == nil {
		t.Error("a line with no kind parsed")
	}
}

// An event may carry the step it belongs to, which goes
// out and comes back as it was, and a v1 line written before the key was
// added reads as it did, with no step (an optional key bumps no v).
//
// What it costs when this fails: a hook event joins no turn, or every
// event written before the key stops reading.
func TestStepField(t *testing.T) {
	t.Parallel()
	at := moment()
	b, err := Encode(Event{Project: "acme", Machine: "box", Kind: ToolBefore, Src: "hook", TS: at, V: Version, Step: "msg_01"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"step":"msg_01"`) {
		t.Errorf("the line holds no step: %s", b)
	}
	if e, err := Parse(b); err != nil || e.Step != "msg_01" {
		t.Errorf("read back: %+v %v", e, err)
	}
	old := `{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","machine":"box","project":"acme","kind":"tool.before","src":"hook","data":{"tool":"Bash"}}`
	if e, err := Parse([]byte(old)); err != nil || e.Step != "" || e.Str("tool") != "Bash" {
		t.Errorf("a v1 line without a step: %+v %v", e, err)
	}
	if b, _ := Encode(Event{Project: "acme", Kind: ToolBefore, Src: "hook", TS: at, V: Version}); strings.Contains(string(b), `"step"`) {
		t.Errorf("an event with no step writes one: %s", b)
	}
}

// An event may carry the run it is part of and the
// config version that run started on, so a fact knows its version with no
// join (principle 7). Both go out and come back as they were, and a v1
// line written before them reads as it did, with both empty.
//
// What it costs when this fails: a fact is read against the wrong
// config, or every event written before the keys stops reading.
func TestEnvelopeRunAndConfig(t *testing.T) {
	t.Parallel()
	at := moment()
	b, err := Encode(Event{Project: "acme", Machine: "box", Kind: ToolBefore, Src: "hook", TS: at, V: Version, RunID: "run-7", ConfigVer: "cfg-3"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"run_id":"run-7"`) || !strings.Contains(string(b), `"config_version":"cfg-3"`) {
		t.Errorf("the line holds no run or config version: %s", b)
	}
	if e, err := Parse(b); err != nil || e.RunID != "run-7" || e.ConfigVer != "cfg-3" {
		t.Errorf("read back: %+v %v", e, err)
	}
	old := `{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","machine":"box","project":"acme","kind":"tool.before","src":"hook","data":{"tool":"Bash"}}`
	if e, err := Parse([]byte(old)); err != nil || e.RunID != "" || e.ConfigVer != "" || e.Str("tool") != "Bash" {
		t.Errorf("a v1 line without them: %+v %v", e, err)
	}
	if b, _ := Encode(Event{Project: "acme", Kind: ToolBefore, Src: "hook", TS: at, V: Version}); strings.Contains(string(b), `"run_id"`) || strings.Contains(string(b), `"config_version"`) {
		t.Errorf("an event with neither writes them: %s", b)
	}
}

// Ids are ULIDs, 26 characters of Crockford's base32 that sort by their
// time and parse back with oklog's ulid.Parse to it: the form every event carries.
func TestIDsSortByTime(t *testing.T) {
	t.Parallel()
	at := moment()
	a, b := NewID(at), NewID(at.Add(time.Millisecond))
	if len(a) != 26 || a >= b || strings.ContainsAny(a, "ILOU") {
		t.Errorf("%s %s", a, b)
	}
	if id, err := ulid.Parse(a); err != nil || !ulid.Time(id.Time()).Equal(at.Truncate(time.Millisecond)) {
		t.Errorf("%s parses to %v, %v, want %v", a, ulid.Time(id.Time()), err, at)
	}
	if NewID(time.Unix(0, 0))[:10] != "0000000000" {
		t.Errorf("the epoch's id: %s", NewID(time.Unix(0, 0)))
	}
}

// Parse never panics, what it accepts encodes again, and it accepts no
// line that names content.
func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","project":"acme","kind":"tool.before","src":"hook","data":{"tool":"Bash"}}`))
	f.Add([]byte(`{"v":2}`))
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","machine":7,"kind":"tool.before","src":"hook"}`))
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-10-21T08:14:03Z","machine":"box","kind":"tool.before","src":"hook"}`))
	f.Add([]byte(`{`))
	f.Add([]byte(`{"v":1,"id":"x","ts":"2026-11-04T03:00:00Z","project":"acme","kind":"tool.after","src":"hook","data_blob":"` + strings.Repeat("ab", 32) + `","data_bytes":-20013}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := Parse(b)
		if err != nil {
			return
		}
		if e.DataBlob != "" || e.DataBytes != 0 {
			t.Errorf("Parse read a line naming content of %d bytes under %q", e.DataBytes, e.DataBlob)
		}
		if _, err := Encode(e); err != nil && !strings.Contains(err.Error(), "does not fit") {
			t.Errorf("a parsed event does not encode: %v", err)
		}
	})
}
