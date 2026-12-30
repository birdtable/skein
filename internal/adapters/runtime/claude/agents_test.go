package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// derived is what an entry of the list derives to, with its process alive.
func derived(l Listed) contract.Derived {
	rd := l.read("")
	alive := spec.Unread
	if rd.Err == nil && rd.Record.PID > 0 {
		alive = spec.Yes
	}
	return state.Derive(state.Facts{Record: &rd, Alive: alive})
}

// The list, as a matrix over the versions skein has fixtures for: the
// shape read from 2.1.304, an older one with keys missing, a newer one with
// keys added and background states, and one whose keys were renamed or
// retyped. Each maps as the state table says; a key skein does not know is
// ignored; a missing or retyped key is unread and the agent unknown, never
// idle.
//
// What it costs when this fails: a Claude update makes every agent idle,
// or a session that waits on a person reads as working.
func TestTheListReadsEveryVersionsShape(t *testing.T) {
	type want struct {
		state  contract.State
		note   string
		unread string
	}
	for _, tc := range []struct {
		file string
		bad  int
		want []want
	}{
		{"2.1.304.json", 0, []want{{contract.Working, "", ""}, {contract.WaitingOnYou, "permission prompt", ""}, {contract.Idle, "", ""}}},
		{"2.1.306.json", 0, []want{{contract.Working, "", ""}, {contract.WaitingOnYou, "permission prompt", ""}, {contract.Idle, "", ""}}},
		// The shape read live from 2.1.312, its values made up
		{"2.1.312.json", 0, []want{{contract.Working, "", ""}, {contract.Idle, "", ""}}},
		// The shape read live from 2.1.340, its values made up
		{"2.1.340.json", 0, []want{{contract.Working, "", ""}, {contract.WaitingOnYou, "dialog open", ""}, {contract.Idle, "", ""}}},
		// The shape read live from 2.1.355, its values made up
		{"2.1.355.json", 0, []want{{contract.Working, "", ""}, {contract.Idle, "", ""}}},
		// The shape read live from 2.1.358, the release's, its values made up.
		// Its background entry has no status, which is counted unread; its
		// state says it waits.
		{"2.1.358.json", 0, []want{{contract.Working, "", ""}, {contract.Idle, "", ""}, {contract.WaitingOnYou, "", "status"}}},
		{"2.1.200-older.json", 0, []want{{contract.Working, "", "kind"}, {contract.WaitingOnYou, "", "kind"}}},
		{"2.2.0-newer.json", 0, []want{{contract.Working, "", ""}, {contract.Idle, state.Parked, ""}, {contract.Unknown, "", ""}, {contract.StoppedUnexpectedly, "", ""}}},
		{"3.0.0-renamed.json", 1, []want{{contract.Unknown, "", "sessionId,kind,status,pid,startedAt"}, {contract.Idle, "", ""}}},
	} {
		b, err := os.ReadFile(filepath.Join("testdata", "compat", tc.file))
		if err != nil {
			t.Fatal(err)
		}
		got, bad, err := ParseAgents(b)
		if err != nil || bad != tc.bad || len(got) != len(tc.want) {
			t.Fatalf("%s: %d entries, %d bad, %v", tc.file, len(got), bad, err)
		}
		for i, w := range tc.want {
			d := derived(got[i])
			if d.State != w.state || d.Note != w.note || strings.Join(got[i].Unread, ",") != w.unread {
				t.Errorf("%s #%d: %s %q unread %v (%s), want %s %q %s", tc.file, i, d.State, d.Note, got[i].Unread, d.Why, w.state, w.note, w.unread)
			}
		}
	}
}

// A background session is read by its id and state, with no process.
//
// What it costs when this fails: a session that waits in the background
// cannot be named or told from one that ended.
func TestABackgroundEntryWithNoProcessIsRead(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("testdata", "compat", "2.1.358.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := ParseAgents(b)
	if err != nil || len(got) != 3 {
		t.Fatalf("%d entries, %v", len(got), err)
	}
	if r := got[2].Record; r.Kind != "background" || r.ShortID != "a1b2c3d4" || r.BgState != "blocked" || r.PID != 0 {
		t.Errorf("read %+v", r)
	}
}

// Output that is not one array is refused whole: a guess from half of it
// would be a reading nobody took.
func TestOutputThatIsNotAListIsRefused(t *testing.T) {
	for _, b := range []string{"", "{}", `{"sessionId": "x"}`, "[", `[{"a":1}`, "[] []", "null", `[1,2`} {
		if _, _, err := ParseAgents([]byte(b)); err == nil {
			t.Errorf("%q was read as a list", b)
		}
	}
	got, bad, err := ParseAgents([]byte(`[null, 7, "x", {"sessionId": "` + strings.Repeat("a", MaxField+1) + `", "pid": 1, "cwd": "/x", "status": "idle", "kind": "interactive", "startedAt": 1}]`))
	if err != nil || bad != 3 || len(got) != 1 || !slices.Contains(got[0].Unread, "sessionId") {
		t.Errorf("%+v %d %v", got, bad, err)
	}
	many := "[" + strings.Repeat("{},", MaxListed) + "{}]"
	if _, _, err := ParseAgents([]byte(many)); err == nil {
		t.Error("a list longer than MaxListed was read")
	}
}

// FuzzParseAgents: whatever claude prints, the reader returns entries or an
// error and never panics, and every entry it returns stays inside its
// bounds.
func FuzzParseAgents(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "compat", "*.json"))
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`[{"pid": 1e99, "startedAt": -1, "status": "\u0000"}]`))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, _, err := ParseAgents(b)
		if err != nil {
			return
		}
		if len(got) > MaxListed {
			t.Fatalf("%d entries", len(got))
		}
		for _, l := range got {
			r := l.Record
			for _, s := range []string{r.SessionID, r.Cwd, r.Name, r.Status, r.Kind, r.WaitingFor, r.ShortID, r.BgState} {
				if len(s) > MaxField {
					t.Fatalf("a %d-byte value", len(s))
				}
			}
			if r.PID < 0 || r.StartedAt < 0 {
				t.Fatalf("a negative number: %+v", r)
			}
			_ = derived(l)
		}
	})
}
