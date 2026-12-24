package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Runtime = (*Claude)(nil)

const sid = "0f1e2d3c-4b5a-4968-8776-655443322110"

// Goldens: the command line for a hub, a lead and a builder carries
// each one's context as --autocompact, the minted session id, the name and
// Remote Control in the = form, and the prompt last after --, so a prompt
// that starts with a dash is not read as a flag.
//
// What it costs when this fails: a session compacts at Claude's default, a
// conversation skein cannot find again, or a prompt eaten as an option.
func TestTheCommandLineCarriesEachAgentsFlags(t *testing.T) {
	c := &Claude{}
	for _, tc := range []struct {
		s    spec.StartSpec
		want string
	}{
		{spec.StartSpec{Project: "acme", Agent: "hub", SessionID: sid, Name: "acme hub", Model: "opus", Effort: "high", Context: 400_000, RemoteControl: true, Prompt: "Read your card."},
			"claude --session-id " + sid + " '--name=acme hub' --model opus --effort high --autocompact 400000 '--remote-control=acme · hub' -- 'Read your card.'"},
		{spec.StartSpec{Project: "acme", Agent: "shop-lead", SessionID: sid, Context: 300_000, PluginDir: "/s/plugin", Settings: "/s/settings.json"},
			"claude --session-id " + sid + " --autocompact 300000 --plugin-dir /s/plugin --settings /s/settings.json"},
		{spec.StartSpec{Project: "acme", Agent: "builder-2", SessionID: sid, Context: 200_000, RemoteControl: true, Prompt: "-p is not a flag here"},
			"claude --session-id " + sid + " --autocompact 200000 '--remote-control=acme · builder-2' -- '-p is not a flag here'"},
	} {
		got, err := c.Start(tc.s)
		if err != nil {
			t.Fatal(err)
		}
		if line := argvLine(got.Argv); line != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.s.Agent, line, tc.want)
		}
		if got.Env["SKEIN_AGENT"] != tc.s.Agent || got.Env["SKEIN_PROJECT"] != "acme" {
			t.Errorf("%s: env %v", tc.s.Agent, got.Env)
		}
	}
	if _, err := c.Start(spec.StartSpec{Agent: "hub", SessionID: "hub-1"}); err == nil {
		t.Error("a session id that is not a UUID was let through")
	}
}

// The line typed to link a session to Remote Control again after a switch of
// account carries the name the start passed as --remote-control=, so the
// session is listed under one name before and after.
//
// What it costs when this fails: a re-linked session shows on the phone under
// another name, or a bare /remote-control asks a person for one.
func TestTheRelinkCarriesTheNameTheStartPassed(t *testing.T) {
	t.Parallel()
	got, err := (&Claude{}).Start(spec.StartSpec{Project: "acme", Agent: "builder-2", SessionID: sid, RemoteControl: true})
	if err != nil {
		t.Fatal(err)
	}
	var name string
	for _, a := range got.Argv {
		if v, ok := strings.CutPrefix(a, "--remote-control="); ok {
			name = v
		}
	}
	if name == "" || spec.RemoteControlCommand("acme", "builder-2", "2.1.346") != "/remote-control "+name {
		t.Errorf("start passed %q, the relink types %q", name, spec.RemoteControlCommand("acme", "builder-2", "2.1.346"))
	}
}

// A resume picks up the session the binding names, with the same flags and
// no prompt, and refuses one with no id.
func TestAResumeNamesItsSession(t *testing.T) {
	c := &Claude{}
	got, err := c.Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "hub", Model: "opus", Prompt: "ignored"})
	if err != nil || argvLine(got.Argv) != "claude --resume "+sid+" --model opus" {
		t.Errorf("%v %v", got.Argv, err)
	}
	if _, err := c.Resume(spec.SessionRef{}, spec.StartSpec{Agent: "hub"}); err == nil {
		t.Error("a resume with no session id was let through")
	}
}

// An agent woken by a message starts with the notes held for it as its
// prompt, after its start prompt, and a resume has them alone, after --:
// a note written before a session starts never reaches its hook.
func TestAWokenAgentsNotesAreItsPrompt(t *testing.T) {
	c := &Claude{}
	wake := "skein (hub, 10:04Z): -take ticket 41"
	got, err := c.Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "builder-2", Prompt: "Read your card.", Wake: wake})
	if want := "claude --resume " + sid + " -- 'skein (hub, 10:04Z): -take ticket 41'"; err != nil || argvLine(got.Argv) != want {
		t.Errorf("resume:\n%s\nwant\n%s (%v)", argvLine(got.Argv), want, err)
	}
	got, err = c.Start(spec.StartSpec{Agent: "builder-2", SessionID: sid, Prompt: "Read your card.", Wake: wake})
	if err != nil || got.Argv[len(got.Argv)-2] != "--" || got.Argv[len(got.Argv)-1] != "Read your card. "+wake {
		t.Errorf("start: %q %v", got.Argv, err)
	}
	got, _ = c.Start(spec.StartSpec{Agent: "builder-2", SessionID: sid, Wake: wake})
	if got.Argv[len(got.Argv)-1] != wake {
		t.Errorf("start with no start prompt: %q", got.Argv)
	}
}

// Held notes carry what agents typed: a tab, a zero-width rune, a newline
// between notes. The prompt is one line with none of them, which
// shell.Quote takes, so no note stops a Superset start or resume.
//
// What it costs when this fails: an agent woken through Superset is refused
// for every wake, since each note ends in a newline.
func TestAHeldNotesOddRunesNeverStopTheLine(t *testing.T) {
	t.Parallel()
	c := &Claude{}
	wake := "skein note (hub, 10:04Z): take\tticket\u200b 41\r\nskein note (hub, 10:05Z): \u0301and 42\u0007\n"
	want := "skein note (hub, 10:04Z): take ticket 41 skein note (hub, 10:05Z): and 42"
	start, err := c.Start(spec.StartSpec{Agent: "builder-2", SessionID: sid, Prompt: "Read\tyour card.\n", Wake: wake})
	if err != nil || start.Argv[len(start.Argv)-1] != "Read your card. "+want {
		t.Errorf("start: %q %v", start.Argv, err)
	}
	resume, err := c.Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "builder-2", Wake: wake})
	if err != nil || resume.Argv[len(resume.Argv)-1] != want {
		t.Errorf("resume: %q %v", resume.Argv, err)
	}
	for _, argv := range [][]string{start.Argv, resume.Argv} {
		if _, err := shell.Quote(shell.POSIX, argv); err != nil {
			t.Errorf("shell.Quote refused %q: %v", argv, err)
		}
	}
	if got := oneLine("caf\u0065\u0301 ok"); got != "caf\u0065\u0301 ok" {
		t.Errorf("a mark after a letter was dropped: %q", got)
	}
}

// Detect reads the version claude prints, through the runner it is given,
// and by default through Exec, which a test may not point at the machine's
// claude.
func TestDetectRunsOnlyWhatItIsGiven(t *testing.T) {
	t.Setenv("SKEIN_CLAUDE", "")
	if _, err := (&Claude{}).Detect(context.Background()); !errors.Is(err, ErrInTest) {
		t.Errorf("the default Detect ran something: %v", err)
	}
	var ran []string
	c := &Claude{Run: func(_ context.Context, call Call) ([]byte, error) {
		ran = append(ran, call.String())
		return []byte("2.1.304 (Claude Code)\n"), nil
	}}
	info, err := c.Detect(context.Background())
	if err != nil || info.Version != "2.1.304" || len(ran) != 1 || ran[0] != "claude --version" {
		t.Errorf("%+v %v %v", info, err, ran)
	}
	c.Run = func(context.Context, Call) ([]byte, error) { return []byte("hello"), nil }
	if _, err := c.Detect(context.Background()); err == nil {
		t.Error("an answer with no version was read as one")
	}
}

// Sessions reads the home CLAUDE_CONFIG_DIR names, never the machine's
// ~/.claude in a test: the list through the fake, then the records.
func TestSessionsReadsTheEnvironmentsHome(t *testing.T) {
	fake(t)
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	reads, err := (&Claude{}).Sessions(context.Background())
	if err != nil || len(reads) != 0 {
		t.Errorf("%v %v", reads, err)
	}
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	if err := os.WriteFile(filepath.Join(home, "sessions"), []byte("a file, not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Claude{}).Sessions(context.Background()); err == nil {
		t.Error("a home whose list and records both failed read as empty")
	}
}

// Claude is a session source like any other, so a second runtime is one
// more entry in the registry.
var _ contract.Source = (*Claude)(nil)

// The record files alone are a source too, in the same registry as Claude's
// list.
func TestTheRecordsAloneAreASource(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "7.json"), []byte(`{"pid":7,"cwd":"/x","status":"idle"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var r contract.Sources
	r.MustAdd("records", Records{Dir: d}).MustAdd("claude", &Claude{})
	reads, err := r.All()[0].Sessions(context.Background())
	if err != nil || len(reads) != 1 || reads[0].PID() != 7 || r.All()[0].Name() != spec.SourceRecord {
		t.Errorf("%+v %v", reads, err)
	}
}

// A designer agent drives a browser through Claude in Chrome, which only
// --chrome turns on: skein could not pass it. chrome = true passes --chrome
// on a start and a resume, false --no-chrome, and unset neither, Claude's
// own default. It sits beside the MCP file and its strict switch, which
// name the servers from config files only.
//
// What it costs when this fails: a designer starts with no browser, or an
// agent meant to be without one gets it.
func TestChromeIsPassedAsTheAgentSetsIt(t *testing.T) {
	c := &Claude{}
	on, off := true, false
	for _, tc := range []struct {
		chrome *bool
		want   string
	}{
		{&on, "claude --session-id " + sid + " --chrome --mcp-config /s/mcp.json --strict-mcp-config"},
		{&off, "claude --session-id " + sid + " --no-chrome --mcp-config /s/mcp.json --strict-mcp-config"},
		{nil, "claude --session-id " + sid + " --mcp-config /s/mcp.json --strict-mcp-config"},
	} {
		got, err := c.Start(spec.StartSpec{Agent: "designer", SessionID: sid, Chrome: tc.chrome, MCPConfig: "/s/mcp.json"})
		if err != nil {
			t.Fatal(err)
		}
		if line := argvLine(got.Argv); line != tc.want {
			t.Errorf("start:\n%s\nwant\n%s", line, tc.want)
		}
	}
	// mcp_strict = false: the file beside Claude's own servers, Chrome's
	// among them, with no strict switch
	beside, err := c.Start(spec.StartSpec{Agent: "designer", SessionID: sid, Chrome: &on, MCPConfig: "/s/mcp.json", MCPBeside: true})
	if want := "claude --session-id " + sid + " --chrome --mcp-config /s/mcp.json"; err != nil || argvLine(beside.Argv) != want {
		t.Errorf("beside:\n%s\nwant\n%s", argvLine(beside.Argv), want)
	}
	got, err := c.Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "designer", Chrome: &on})
	if err != nil || argvLine(got.Argv) != "claude --resume "+sid+" --chrome" {
		t.Errorf("resume: %v %v", got.Argv, err)
	}
}

// A ref with a transcript resumes it by its absolute path, and a
// relative one is refused.
func TestAResumeByTranscriptNamesItsPath(t *testing.T) {
	c := &Claude{}
	path := abs("/old/projects/-x/" + sid + ".jsonl")
	got, err := c.Resume(spec.SessionRef{ID: sid, Transcript: path}, spec.StartSpec{Agent: "hub"})
	if want := []string{"claude", "--resume", path}; err != nil || !slices.Equal(got.Argv, want) {
		t.Errorf("%v %v", got.Argv, err)
	}
	if _, err := c.Resume(spec.SessionRef{ID: sid, Transcript: "x/" + sid + ".jsonl"}, spec.StartSpec{Agent: "hub"}); err == nil {
		t.Error("a relative transcript was let through")
	}
}

// Claude declares its capabilities by name, the six it held as flags:
// FailClosed is guard-closed, Waiting waiting, LiveRecord status, Messaging
// messaging, RemoteCtl attach and SessionID session-id; and output-rewrite,
// since PostToolUse's updatedToolOutput rewrites a tool's output.
//
// What it costs when this fails: a check that reads guard-closed finds
// Claude without it, and the push gate's hook is set to fail open.
func TestClaudeDeclaresItsCapabilitiesByName(t *testing.T) {
	got := (&Claude{}).Caps()
	want := []spec.Capability{spec.CapGuardClosed, spec.CapWaiting, spec.CapStatus, spec.CapMessaging, spec.CapAttach, spec.CapSessionID, spec.CapOutputRewrite}
	for _, c := range want {
		if !got.Has(c) {
			t.Errorf("Claude does not declare %s", c)
		}
	}
	for c, on := range got {
		if !on || !slices.Contains(want, c) {
			t.Errorf("Claude declares %s = %v, which no flag of its mapped to", c, on)
		}
	}
}

// A resume with account_dialog = resume carries Claude's own switch that
// keeps its "This session belongs to another account" dialog shut, and any
// other resume or start carries none.
//
// What it costs when this fails: a resume on another account sits at the
// dialog before its brief, or every session loses a dialog its roster wanted.
func TestAResumePastTheAccountDialogCarriesClaudesSwitch(t *testing.T) {
	t.Parallel()
	c := &Claude{}
	past, err := c.Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "hub", PastAccountDialog: true})
	if err != nil || past.Env[AccountDialogVar] != "1" || AccountDialogVar != "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG" {
		t.Errorf("a resume past the dialog: %v %v", past.Env, err)
	}
	plain, err := c.Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "hub"})
	if _, set := plain.Env[AccountDialogVar]; err != nil || set {
		t.Errorf("a resume that asks nothing: %v %v", plain.Env, err)
	}
	start, err := c.Start(spec.StartSpec{Agent: "hub", SessionID: sid, PastAccountDialog: true})
	if _, set := start.Env[AccountDialogVar]; err != nil || set {
		t.Errorf("a fresh start, which meets no dialog: %v %v", start.Env, err)
	}
}

// abs is the rooted path p made absolute on this system, which on Windows
// gives it a drive.
func abs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		panic(err)
	}
	return a
}

// shutOff puts in the folder dir's place a link to itself, which no account
// can list, root either, on any system, and which is not absent. The link is
// made while dir is a folder: Windows tells a link to a folder from a link to
// a file.
func shutOff(t *testing.T, dir string) {
	t.Helper()
	link := dir + ".link"
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(link, dir); err != nil {
		t.Fatal(err)
	}
}
