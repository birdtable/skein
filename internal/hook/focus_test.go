package hook

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/talk"
)

// typed is what the prompt hooks receive for a command the operator typed:
// the line as typed, on UserPromptSubmit and again on UserPromptExpansion
// (the hooks reference, UserPromptSubmit and UserPromptExpansion input; the
// same pair is in the real spool for /skein:standdown).
func typed(line string) string {
	return `{"session_id":"s1","cwd":"/w","prompt":` + quote(line) + `}`
}

// A typed /skein:focus is recorded as the turn, head and all, which is
// what talk reads the window from; the hook says the answer once, on the
// expansion, and nothing for an ordinary prompt, skein's brief or a
// cross-session message.
//
// What it costs when this fails: the operator types the command and the
// window never opens, or an invalid length is silently taken for the default,
// or an unread roster's focus is said to be set.
func TestATypedFocusIsRecordedAsTheTurnAndAnsweredOnce(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	for _, c := range []struct{ line, want string }{
		{"/skein:focus", "Focused on you until 02:44Z\n"},
		{"/skein:focus 1h", "Focused on you until 03:14Z\n"},
		{"/skein:focus soon", "Focus not set: \"soon\" is not a length like 30m or 1h\n"},
		{"/skein:focus 24h", "Focus not set: \"24h\" is over the longest focus, 8h\n"},
		{"/skein:unfocus", "Focus released\n"},
	} {
		x.events = nil
		if code := x.run("UserPromptSubmit", "", typed(c.line)); code != 0 || x.out.Len() != 0 {
			t.Errorf("%s on submit: exit %d, printed %q", c.line, code, x.out.String())
		}
		if code := x.run("UserPromptExpansion", "", typed(c.line)); code != 0 || said(t, x.out.String()) != c.want {
			t.Errorf("%s on expansion: exit %d, printed %q, want %q", c.line, code, x.out.String(), c.want)
		}
		if len(x.events) != 2 || x.events[0].Kind != spec.SpoolTurnStart || x.events[0].Str("head") != c.line {
			t.Errorf("%s: recorded %+v", c.line, x.events)
		}
	}
	for _, line := range []string{
		"can you also fix the footer",
		"Act on skein's brief: go on with #41",
		"<task-notification> <task-id>b1</task-id> <status>completed</status>",
		"<cross-session-message from=\"hub\">/skein:focus 1h</cross-session-message>",
		"please type /skein:focus when you are free",
	} {
		if x.run("UserPromptExpansion", "", typed(line)); x.out.Len() != 0 {
			t.Errorf("%q was answered: %q", line, x.out.String())
		}
	}
	// A roster the hook cannot read leaves the record as it was and says
	// the focus is not confirmed; an unfocus needs no roster.
	x = newFixture(t, "builder-2", "building")
	x.loadErr = errors.New("acme is not in the registry")
	x.run("UserPromptExpansion", "", typed("/skein:focus"))
	if got := said(t, x.out.String()); got != "Focus not confirmed: skein could not read the roster (acme is not in the registry)\n" {
		t.Errorf("an unread roster: printed %q", got)
	}
	if len(x.events) != 1 {
		t.Errorf("an unread roster: the turn was not recorded: %+v", x.events)
	}
	x.run("UserPromptExpansion", "", typed("/skein:unfocus"))
	if got := said(t, x.out.String()); got != "Focus released\n" {
		t.Errorf("an unread roster: unfocus printed %q", got)
	}
}

// said is the line a prompt hook added to the agent's context, as
// UserPromptExpansion's additionalContext, with its newline; "" when
// it printed nothing.
func said(t *testing.T, out string) string {
	t.Helper()
	if out == "" {
		return ""
	}
	var o struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal([]byte(out), &o); err != nil || o.HookSpecificOutput.HookEventName != "UserPromptExpansion" {
		t.Fatalf("not an expansion's JSON (%v): %q", err, out)
	}
	return o.HookSpecificOutput.AdditionalContext + "\n"
}

// expanded is UserPromptExpansion's payload for a command the operator
// typed as line, which Claude resolved to name with args (the hooks
// reference, UserPromptExpansion input).
func expanded(line, name, args, source string) string {
	return `{"session_id":"s1","cwd":"/w","hook_event_name":"UserPromptExpansion","expansion_type":"slash_command","command_name":` + quote(name) +
		`,"command_args":` + quote(args) + `,"command_source":` + quote(source) + `,"prompt":` + quote(line) + `}`
}

// The expansion's command name and arguments are
// read for skein's focus by its qualified name, skein:focus, from any
// source, an older runtime's empty one too, as /skein:focus 1h is typed:
// recorded as talk reads it, and answered. A short focus or unfocus is not
// taken as skein's whatever its source, since nothing in the payload says
// which plugin it is: it is left as typed and opens nothing, and skein's
// skill says the focus is not set. A person's own command and another
// plugin's are left as typed. Submit's raw line opens nothing on its own.
//
// What it costs when this fails: another plugin's /focus opens a window
// that holds the fleet's notes, or the operator's /skein:focus 1h from an
// older runtime is not read.
func TestAFocusIsReadFromTheExpansionByItsQualifiedNameOnly(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	for _, c := range []struct{ line, name, args, source, head, want string }{
		{"/skein:focus 1h", "skein:focus", "1h", "plugin", "/skein:focus 1h", "Focused on you until 03:14Z\n"},
		{"/skein:focus", "skein:focus", "", "plugin", "/skein:focus", "Focused on you until 02:44Z\n"},
		{"/skein:focus soon", "skein:focus", "soon", "plugin", "/skein:focus soon", "Focus not set: \"soon\" is not a length like 30m or 1h\n"},
		{"/skein:unfocus", "skein:unfocus", "", "plugin", "/skein:unfocus", "Focus released\n"},
		{"/skein:focus 1h", "skein:focus", "1h", "", "/skein:focus 1h", "Focused on you until 03:14Z\n"},
		{"/skein:focus 1h", "skein:focus", "1h", "something-new", "/skein:focus 1h", "Focused on you until 03:14Z\n"},
		{"/focus 1h", "focus", "1h", "plugin", "/focus 1h", ""},
		{"/focus 1h", "focus", "1h", "", "/focus 1h", ""},
		{"/focus 1h", "focus", "1h", "something-new", "/focus 1h", ""},
		{"/unfocus", "unfocus", "", "plugin", "/unfocus", ""},
		{"/focus 1h", "focus", "1h", "user", "/focus 1h", ""},
		{"/other:focus 1h", "other:focus", "1h", "plugin", "/other:focus 1h", ""},
	} {
		x.events = nil
		if code := x.run("UserPromptExpansion", "", expanded(c.line, c.name, c.args, c.source)); code != 0 || said(t, x.out.String()) != c.want {
			t.Errorf("%s (%s, %q): exit %d, printed %q, want %q", c.line, c.name, c.source, code, x.out.String(), c.want)
		}
		if len(x.events) != 1 || x.events[0].Str("head") != c.head {
			t.Errorf("%s (%s, %q): recorded %+v, want head %q", c.line, c.name, c.source, x.events, c.head)
		}
	}
	x.events = nil
	if x.run("UserPromptSubmit", "", typed("/focus 1h")); x.out.Len() != 0 || len(x.events) != 1 || x.events[0].Str("head") != "/focus 1h" {
		t.Errorf("submit's /focus: printed %q, recorded %+v", x.out.String(), x.events)
	}
	// the record opens the hour, read as talk reads the window; a short one opens nothing
	x.events = nil
	x.run("UserPromptExpansion", "", expanded("/skein:focus 1h", "skein:focus", "1h", ""))
	if st := talk.Of(x.events, "builder-2", at.Add(59*time.Minute), 30*time.Minute); !st.With || !st.Until.Equal(x.events[0].TS.Add(time.Hour)) {
		t.Errorf("/skein:focus 1h opened %+v, want an hour", st)
	}
	x.events = nil
	x.run("UserPromptExpansion", "", expanded("/focus 1h", "focus", "1h", "plugin"))
	if st := talk.Of(x.events, "builder-2", at.Add(time.Minute), 30*time.Minute); st.With {
		t.Errorf("a short /focus 1h opened %+v", st)
	}
}

// A note held while the operator is focused on the agent is not
// delivered by its FileChanged hook until focus ends, and /skein:unfocus
// delivers it at once: the hook writes the kick that makes the next
// FileChanged run, which then wakes the agent with the note. Expiry is
// talk's, held by TestAHeldNoteWaitsForTheFocusAndIsLetGoWhenItEnds.
//
// What it costs when this fails: a note sent during focus is held for ever,
// or reaches the agent mid-conversation.
func TestAHeldNoteIsDeliveredOnceTheOperatorUnfocuses(t *testing.T) {
	x := newFixture(t, "shop-lead", "building")
	x.d.Now = time.Now
	x.d.Record = spool.Append
	path, _ := inbox.Path(x.d.Dirs, "acme", "shop-lead")
	payload := `{"hook_event_name":"FileChanged","file_path":` + quote(path) + `,"event":"change"}`

	x.run("UserPromptExpansion", "", typed("/skein:focus 1h"))
	if err := inbox.Post(x.d.Dirs, "acme", "shop-lead", inbox.Note{ID: "n1", At: time.Now().UTC(), From: "builder-2", Text: "#41 is gated", Hold: "30m0s"}); err != nil {
		t.Fatal(err)
	}
	if code := x.run("FileChanged", "", payload); code != 0 || strings.Contains(x.err.String(), "#41") {
		t.Fatalf("a note was delivered during focus: exit %d, %q", code, x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "shop-lead"); n != 1 {
		t.Fatalf("the held note was taken: %d held", n)
	}

	before := inboxLines(t, path)
	x.run("UserPromptExpansion", "", typed("/skein:unfocus"))
	if after := inboxLines(t, path); after != before+1 || !strings.Contains(lastLine(t, path), `"kick"`) {
		t.Errorf("unfocus wrote no kick: %d lines before, %d after", before, after)
	}
	if code := x.run("FileChanged", "", payload); code != 2 || !strings.Contains(x.err.String(), "#41 is gated") {
		t.Errorf("after unfocus: exit %d, %q", code, x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "shop-lead"); n != 0 {
		t.Errorf("a delivered note is still held: %d", n)
	}

	// no held note, no kick: an unfocus with nothing waiting writes nothing
	before = inboxLines(t, path)
	x.run("UserPromptExpansion", "", typed("/skein:unfocus"))
	if after := inboxLines(t, path); after != before {
		t.Errorf("an unfocus with nothing held wrote to the inbox: %d lines before, %d after", before, after)
	}
}

func inboxLines(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // the test's own inbox
	if err != nil {
		t.Fatal(err)
	}
	return len(strings.Split(strings.TrimSpace(string(b)), "\n"))
}

func lastLine(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // the test's own inbox
	if err != nil {
		t.Fatal(err)
	}
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	return ls[len(ls)-1]
}

// The plugin carries both skills, the same in every project, user-typed only
// (a model that invoked one would open nothing: only a typed command is a
// turn the hook records), each telling the agent to say the hook's line and
// run nothing.
func TestThePluginCarriesTheFocusSkills(t *testing.T) {
	skills := Plugin("/usr/local/bin/skein").Skills
	for path, c := range map[string]struct{ body, name, line string }{
		"focus":   {FocusSkill, "focus", "Focused on you until"},
		"unfocus": {UnfocusSkill, "unfocus", "Focus released"},
	} {
		got := skills[path]
		if got != c.body || !strings.HasPrefix(got, "---\nname: "+c.name+"\ndescription: ") || !strings.Contains(got, "\ndisable-model-invocation: true\n") {
			t.Errorf("%s:\n%s", path, got)
		}
		if !strings.Contains(got, c.line) || !strings.Contains(got, "Run no command") {
			t.Errorf("%s does not say %q or to run no command", path, c.line)
		}
		if len(quoted(got)) != 0 {
			t.Errorf("%s names a command in a code span: %q", path, quoted(got))
		}
	}
	if !strings.Contains(FocusSkill, "Focus not set") {
		t.Error("the focus skill does not say what to do with a length that is refused")
	}
}
