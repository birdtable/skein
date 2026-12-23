package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// eventRows are a payload for each event the hook registers (Events), each
// as Claude sends it. The FileChanged row names the agent's inbox, which a
// note waits in, so its wake is held too.
var eventRows = map[string]func(t *testing.T) string{
	EvSessionStart: func(*testing.T) string {
		return `{"session_id":"s1","cwd":"/data/skein/acme/agents/builder-2","source":"startup","model":"claude-opus-5-5"}`
	},
	EvUserPromptSubmit: func(*testing.T) string {
		return `{"session_id":"s1","prompt":"<cross-session-message from=\"shop-lead\">take #42 token=ghp_abcdefghijklmnopqrstuvwxyz0123456789</cross-session-message>"}`
	},
	EvUserPromptExpansion: func(*testing.T) string {
		return `{"session_id":"s1","prompt":"/x","command_name":"x","command_source":"plugin"}`
	},
	EvPreToolUse: func(*testing.T) string { return bash("go test ./...") },
	EvPostToolUse: func(*testing.T) string {
		return `{"session_id":"s1","tool_name":"Bash","tool_use_id":"t1"}`
	},
	EvPostToolUseFailure: func(*testing.T) string {
		return `{"session_id":"s1","tool_name":"Bash","tool_use_id":"t2","error":"exit 1"}`
	},
	EvPermissionRequest: func(*testing.T) string { return `{"session_id":"s1","tool_name":"Bash"}` },
	EvNotification:      func(*testing.T) string { return `{"session_id":"s1","notification_type":"permission_prompt"}` },
	EvStop:              func(*testing.T) string { return `{"session_id":"s1","background_tasks":[{"id":"b1"}]}` },
	EvStopFailure:       func(*testing.T) string { return `{"session_id":"s1","error":"rate_limit"}` },
	EvSubagentStart:     func(*testing.T) string { return `{"session_id":"s1","agent_id":"a1","agent_type":"Explore"}` },
	EvSubagentStop:      func(*testing.T) string { return `{"session_id":"s1","agent_id":"a1","agent_type":"Explore"}` },
	EvPreCompact:        func(*testing.T) string { return `{"session_id":"s1","trigger":"auto"}` },
	EvPostCompact:       func(*testing.T) string { return `{"session_id":"s1","trigger":"manual"}` },
	EvPreModelSwitch:    func(*testing.T) string { return `{"session_id":"s1"}` },
	EvPostModelSwitch:   func(*testing.T) string { return `{"session_id":"s1"}` },
	EvElicitation:       func(*testing.T) string { return `{"session_id":"s1"}` },
	EvElicitationResult: func(*testing.T) string { return `{"session_id":"s1"}` },
	EvFileChanged: func(t *testing.T) string {
		path, err := inbox.Path(fixtureDirs(), "acme", "builder-2")
		if err != nil {
			t.Fatal(err)
		}
		if err := inbox.Post(t.Context(), fixtureDirs(), "acme", "builder-2", inbox.Note{ID: "1", At: at, From: "hub", Text: "take #42"}); err != nil {
			t.Fatal(err)
		}
		return `{"session_id":"s1","hook_event_name":"FileChanged","file_path":` + quote(path) + `,"event":"change"}`
	},
	EvSessionEnd: func(*testing.T) string { return `{"session_id":"s1","reason":"exit"}` },
}

// eventAnswer is what the hook did with one event: what it recorded, what
// it printed on each stream, and its exit code.
type eventAnswer struct {
	Event   string            `json:"event"`
	Payload string            `json:"payload"`
	Exit    int               `json:"exit"`
	Stdout  string            `json:"stdout"`
	Stderr  string            `json:"stderr"`
	Records []spec.SpoolEvent `json:"records"`
}

// Each of the events the hook registers, fed a
// payload, records the kinds and data, prints the streams and exits as
// testdata/golden/events.json holds, row by row in Events' order. Every
// event has a row and every row an event, so an event added to Events
// without its answer, or a row for one it lacks, fails here. The moves to
// an edge that parses the event lean on this table: none of them may
// change a row.
//
// What it costs when this fails: a move of the hook's parsing changes what
// an event writes to the spool, and the index, status and the view read
// another session than the one that ran.
func TestEachRegisteredEventHasItsGolden(t *testing.T) {
	for name := range eventRows {
		if !slices.Contains(Events, name) {
			t.Errorf("a row for %s, which Events does not register", name)
		}
	}
	// one world for every row, as one session sees them in turn: a fixture
	// per row was most of the test's time
	x := newFixture(t, "builder-2", "building")
	x.d.Env.PID = 4711
	st := os.Getenv("XDG_STATE_HOME")
	// one golden for every system: the fixture's folders, however this one writes them
	scrub := func(s string) string {
		return scrubPath(scrubPath(s, st, "/state"), filepath.FromSlash("/data"), "/data")
	}
	var answers []eventAnswer
	for _, event := range Events {
		row, ok := eventRows[event]
		if !ok {
			t.Errorf("%s is registered and has no row", event)
			continue
		}
		t.Run(event, func(t *testing.T) {
			x.events = nil
			payload := row(t)
			code := x.run(event, "", payload)
			a := eventAnswer{Event: event, Payload: scrub(payload), Exit: code, Stdout: scrub(x.out.String()), Stderr: scrub(x.err.String()), Records: x.events}
			for i := range a.Records {
				a.Records[i].Data = scrubData(a.Records[i].Data, scrub)
			}
			answers = append(answers, a)
		})
	}
	b, err := json.MarshalIndent(answers, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		golden(t, "events.json", string(b)+"\n")
		return
	}
	// row by row, so a changed answer names its event
	var want []json.RawMessage
	raw, err := os.ReadFile(filepath.Join("testdata", "golden", "events.json"))
	if err == nil {
		err = json.Unmarshal(raw, &want)
	}
	if err != nil {
		t.Fatalf("testdata/golden/events.json: %v (make goldens writes it)", err)
	}
	if len(want) != len(answers) {
		t.Errorf("the golden holds %d events, the hook registers %d (make goldens writes it again)", len(want), len(answers))
	}
	for i, a := range answers {
		got, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		var w bytes.Buffer
		if i < len(want) {
			if err := json.Compact(&w, want[i]); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(got, w.Bytes()) {
			t.Errorf("%s answers otherwise than the golden's row %d (make goldens writes it again):\n--- got\n%s\n--- want\n%s", a.Event, i, got, w.Bytes())
		}
	}
}

// scrubPath is s with each path under root written under as, with '/' between
// its parts: root as it is, and as a JSON string holds it on Windows.
func scrubPath(s, root, as string) string {
	seps := []string{string(filepath.Separator)}
	if filepath.Separator == '\\' {
		seps = []string{`\\`, `\`} // the escaped one first
	}
	for _, sep := range seps {
		from := strings.ReplaceAll(root, string(filepath.Separator), sep)
		under := regexp.MustCompile(regexp.QuoteMeta(from) + `(?:` + regexp.QuoteMeta(sep) + `[\w.-]+)*`)
		s = under.ReplaceAllStringFunc(s, func(p string) string {
			return as + strings.ReplaceAll(p[len(from):], sep, "/")
		})
	}
	return s
}

// scrubData is d with every string scrubbed of the test's state folder.
func scrubData(d map[string]any, scrub func(string) string) map[string]any {
	for k, v := range d {
		if s, ok := v.(string); ok {
			d[k] = scrub(s)
		}
	}
	return d
}
