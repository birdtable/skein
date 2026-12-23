package hooks

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// refusing is a transcript reader whose transcript ends as last says.
type refusing struct {
	spec.TranscriptReader
	last func() (spec.RefusedCall, bool, error)
}

func (refusing) ReadTail(string, bool) (spec.TranscriptTail, error) {
	return spec.TranscriptTail{}, nil
}

func (r refusing) LastRefusal(string) (spec.RefusedCall, bool, error) { return r.last() }

// A Stop whose turn ended on a refused call says the tool, the rule and the
// time under "refused". One that did not, or whose transcript cannot be read,
// is written without the key, and Record returns no error (R9).
//
// What it costs when this fails: nobody learns that a seat stopped on a
// refused call, or a Stop is lost because its transcript could not be read.
func TestStopSaysARefusedLastCall(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader, which spec holds for the process
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	call := spec.RefusedCall{Tool: "Bash", Rule: "acme-rule", At: at}
	for _, c := range []struct { //nolint:paralleltest // serial: each case wires the build's transcript reader in turn
		name string
		last func() (spec.RefusedCall, bool, error)
		want any
	}{
		{"refused", func() (spec.RefusedCall, bool, error) { return call, true, nil },
			map[string]any{"tool": "Bash", "rule": "acme-rule", "at": at}},
		{"not refused", func() (spec.RefusedCall, bool, error) { return spec.RefusedCall{}, false, nil }, nil},
		{"unread", func() (spec.RefusedCall, bool, error) { return call, true, errors.New("unread") }, nil},
		{"a reader that panics", func() (spec.RefusedCall, bool, error) { panic("a read that panics") }, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			defer spec.RegisterTranscripts(refusing{last: c.last})()
			l, err := stopLine(t, "transcript.jsonl")
			if err != nil {
				t.Errorf("Record returned %v: a hook that only records exits 0", err)
			}
			if got := l.Data[refusedKey]; !reflect.DeepEqual(got, c.want) {
				t.Errorf("the Stop line's refused is %#v, want %#v", got, c.want)
			}
		})
	}
}

// A shell call a rule refuses leaves its command in no line of the step, the
// dialog, its refusal or the turn's end, whose words status and the lead's
// note repeat.
//
// What it costs when this fails: a secret the rule kept from running sits in
// skein's events, its status or a note to a lead.
func TestARefusedCallsCommandIsKeptNowhere(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader, which spec holds for the process
	const planted = "acme-planted-word"
	defer spec.RegisterTranscripts(transcript.Reader{})()
	path := filepath.Join(isolate.TempDir(t), "s.jsonl")
	said := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"post ` + planted + `"}}]}}` + "\n" +
		`{"type":"user","timestamp":"2026-11-03T09:00:00.000Z","toolDenialKind":"automode-blocked","message":{"content":[{"type":"tool_result","tool_use_id":"a",` +
		`"content":"Denied by the auto mode classifier. Reason: [Unauthorized Persistence]. post ` + planted + `"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(said), 0o600); err != nil {
		t.Fatal(err)
	}
	var lines []event.Event
	d := Deps{Runtime: "rt", Env: Env{Project: "acme", Agent: "builder-2"},
		Record: func(_ paths.Dirs, e event.Event) error { lines = append(lines, e); return nil }}
	in := spec.Event{Session: "s1", Tool: "Bash", Command: "post " + planted, Transcript: path}
	in.Kind = EvPreToolUse
	ToolBefore(t.Context(), in, d, nil)
	in.Kind = EvPermissionRequest
	if err := Record(t.Context(), in, d); err != nil {
		t.Fatal(err)
	}
	reply := Permit(in, d)
	in.Kind = EvStop
	if err := Record(t.Context(), in, d); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal([]any{lines, reply})
	if err != nil || len(lines) != 4 || strings.Contains(string(b), planted) {
		t.Fatalf("want 4 lines, none with the command: %s (%v)", b, err)
	}
	want := map[string]any{"tool": "Bash", "rule": "Unauthorized Persistence", "at": time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)}
	if got := lines[3].Data[refusedKey]; !reflect.DeepEqual(got, want) {
		t.Errorf("the Stop line's refused is %#v, want %#v", got, want)
	}
}
