package transcript

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

func read(t *testing.T, path string) *File {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p := NewParser(path)
	if err := p.Feed(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	return p.File()
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// One fixture session, read whole: who and when, the turns, the tokens of
// each reply counted once though Claude writes a line per content block,
// the context at a moment, and a torn line counted and skipped.
//
// What it costs when this fails: tokens counted three times over, a step
// shown with its input, or a message nobody can see.
func TestATranscriptReadsAsWhoWhatAndWhen(t *testing.T) {
	f := read(t, "testdata/hub.jsonl")
	if f.SessionID != "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a" || f.Cwd != "/acme-home/agents/hub" || f.Model != "claude-opus-5-5" {
		t.Errorf("who: %q %q %q", f.SessionID, f.Cwd, f.Model)
	}
	if f.Torn != 1 || !f.First.Equal(at("2026-10-21T12:00:05Z")) || !f.Last.Equal(at("2026-10-21T12:22:00Z")) {
		t.Errorf("lines: torn %d, %v to %v", f.Torn, f.First, f.Last)
	}
	var turns int
	var tok Tokens
	for _, m := range f.Minutes {
		turns += m.Turns
		tok.Add(m.Tokens)
	}
	// The card prompt, the task notification, the wrapped message and the
	// peer's; the compaction's summary and the meta line are Claude's own,
	// and a message queued mid-turn starts none.
	if turns != 4 {
		t.Errorf("%d turns", turns)
	}
	// msg_1 once, msg_2 to msg_7, and the sidechain's reply: 8 replies.
	want := Tokens{Input: 10 + 20 + 5 + 5 + 5 + 100 + 5 + 3, Output: 5 + 30 + 40 + 10 + 10 + 100 + 10 + 20,
		CacheRead: 1000 + 1200 + 1300 + 1400 + 1500 + 1600 + 90000, CacheWrite: 200 + 100 + 50 + 10}
	if tok != want {
		t.Errorf("tokens %+v, want %+v", tok, want)
	}
	if c, ok := f.Context(at("2026-10-21T12:21:00Z")); !ok || c != 5+0+1600 {
		t.Errorf("context before the last reply: %d %v", c, ok)
	}
	if c, ok := f.Context(at("2026-10-21T13:00:00Z")); !ok || c != 3+90000+10 {
		t.Errorf("context at the end: %d %v", c, ok)
	}
	if _, ok := f.Context(at("2026-10-21T11:00:00Z")); ok {
		t.Error("a context before the session began")
	}
}

// A step keeps its tool, a short target and its result, never more of its
// input; the call still in flight at the end is the open one.
func TestAStepKeepsItsTargetAndNothingElse(t *testing.T) {
	f := read(t, "testdata/hub.jsonl")
	tools := map[string]Step{}
	for _, s := range f.Steps {
		tools[s.Tool] = s
	}
	if len(f.Steps) != 8 {
		t.Errorf("%d steps, want 8 (the sidechain's is the subagent's)", len(f.Steps))
	}
	if s := tools["Bash"]; s.Target != "go test ./..." {
		t.Errorf("the last Bash: %+v", s)
	}
	if s := f.Steps[1]; s.Target != "gh pr list --repo acme/shop" || s.OK == nil || *s.OK || *s.Millis != 2000 {
		t.Errorf("a failed command: %+v", s)
	}
	if s := tools["Read"]; s.Target != "/acme-home/fleet/roles/orchestrator.md" || !*s.OK || *s.Millis != 400 {
		t.Errorf("read: %+v", s)
	}
	if f.Open == nil || f.Open.Tool != "Edit" || f.Open.Target != "/acme-home/fleet/runs/core.md" {
		t.Errorf("the step in flight: %+v", f.Open)
	}
	raw, _ := os.ReadFile("testdata/hub.jsonl")
	if !bytes.Contains(raw, []byte("never kept")) {
		t.Fatal("the fixture lost its planted input")
	}
	for _, s := range f.Steps {
		if strings.Contains(s.Target, "never kept") {
			t.Errorf("a step kept its input: %+v", s)
		}
	}
	if strings.Contains(f.LastText, "never kept") || f.LastText != "Done: #41 shipped." {
		t.Errorf("last text %q", f.LastText)
	}
}

// A message each way, MCP calls with their errors, a subagent with its
// tokens, a background shell that ended, and a compaction.
func TestATranscriptsMessagesMCPAndBackgroundWork(t *testing.T) {
	f := read(t, "testdata/hub.jsonl")
	if len(f.Sent) != 1 || f.Sent[0].To != "shop-lead" || f.Sent[0].Text != "Ship  #41\nwhen green." || f.Sent[0].Summary != "ship 41" ||
		!*f.Sent[0].OK || f.Sent[0].MsgID != "m-1" {
		t.Errorf("sent: %+v", f.Sent)
	}
	// The wrapper alone, a peer's origin at a turn, and one queued mid-turn
	// that Claude wrote twice and is read once.
	if len(f.Received) != 3 || f.Received[0].From != "shop-lead" || f.Received[0].Text != "#41 is  green." || f.Received[0].MsgID != "" ||
		f.Received[1].From != "builder-2" || f.Received[1].Text != "gate is red" || f.Received[1].MsgID != "m-9" ||
		f.Received[2].MsgID != "m-10" || f.Received[2].Text != "now green" {
		t.Errorf("received: %+v", f.Received)
	}
	mcp := map[string]MCPCall{}
	for _, c := range f.MCP {
		mcp[c.Server+"/"+c.Tool] = c
	}
	if c := mcp["github/get_pull_request"]; c.Calls != 1 || c.Errors != 0 {
		t.Errorf("github: %+v", c)
	}
	if c := mcp["plugin_acme_jira/create_issue"]; c.Calls != 1 || c.Errors != 1 {
		t.Errorf("a plugin's server: %+v", mcp)
	}
	if len(f.Background) != 2 {
		t.Fatalf("background: %+v", f.Background)
	}
	sub, sh := f.Background[0], f.Background[1]
	if sub.Kind != "subagent" || sub.What != "Explore: find the gate" || sub.Status != "completed" || sub.Tokens == nil || *sub.Tokens != 4200 || sub.End == nil {
		t.Errorf("the subagent: %+v", sub)
	}
	if sh.Kind != "shell" || sh.ID != "bash_1" || sh.Status != "completed" || sh.End == nil || !sh.End.Equal(at("2026-10-21T12:09:00Z")) {
		t.Errorf("the shell: %+v", sh)
	}
	if len(f.Compactions) != 1 || len(f.Starts) != 1 {
		t.Errorf("compactions %v, starts %v", f.Compactions, f.Starts)
	}
}

// A file that grows is read from where it stopped, and a line Claude has
// not finished writing waits for the rest of it.
func TestAGrowingTranscriptIsReadFromWhereItStopped(t *testing.T) {
	all, _ := os.ReadFile("testdata/hub.jsonl")
	whole := read(t, "testdata/hub.jsonl")
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	c := NewCache()
	cutAt := bytes.Index(all, []byte("toolu_3")) // mid-line
	if err := os.WriteFile(path, all[:cutAt], 0o600); err != nil {
		t.Fatal(err)
	}
	f1, err := c.Read(path)
	if err != nil || len(f1.Sent) != 0 {
		t.Fatalf("%+v %v", f1, err)
	}
	if again, _ := c.Read(path); again != f1 {
		t.Error("an unchanged file was read again")
	}
	fh, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = fh.Write(all[cutAt:])
	_ = fh.Close()
	f2, err := c.Read(path)
	if err != nil || len(f2.Sent) != 1 || len(f2.Steps) != len(whole.Steps) || f2.Torn != whole.Torn || f2.Lines != whole.Lines {
		t.Errorf("after the rest: %d sent, %d steps, %d torn, %d lines; want %d steps, %d torn, %d lines",
			len(f2.Sent), len(f2.Steps), f2.Torn, f2.Lines, len(whole.Steps), whole.Torn, whole.Lines)
	}
	if len(f1.Sent) != 0 {
		t.Error("a later read changed what an earlier one returned")
	}
	_ = os.WriteFile(path, all[:100], 0o600)
	if f3, err := c.Read(path); err != nil || f3.Lines > 1 {
		t.Errorf("a file that shrank: %+v %v", f3, err)
	}
	_ = os.Remove(path)
	if _, err := c.Read(path); err == nil || c.Len() != 0 {
		t.Errorf("a file swept away: %v, %d held", err, c.Len())
	}
	_, _ = c.Read("testdata/hub.jsonl")
	c.Forget(map[string]bool{})
	if c.Len() != 0 {
		t.Error("forget kept a file")
	}
}

// G-490: a cache holds at most its bound of files, and lets go of the one
// read least recently, so a view open for a month holds what it reads now.
//
// What it costs when this fails: the view's memory grows with every
// transcript it has ever read, until the machine pages.
func TestACacheLetsGoOfTheLeastRecentlyRead(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 3)
	for i := range paths {
		paths[i] = filepath.Join(dir, string(rune('a'+i))+".jsonl")
		if err := os.WriteFile(paths[i], []byte(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"x"}}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := NewCacheOf(2)
	for _, p := range []string{paths[0], paths[1], paths[0], paths[2]} {
		if _, err := c.Read(p); err != nil {
			t.Fatal(err)
		}
	}
	if c.Len() != 2 {
		t.Fatalf("a cache of 2 holds %d", c.Len())
	}
	kept := map[string]bool{}
	for p := range c.files {
		kept[p] = true
	}
	if !kept[paths[0]] || !kept[paths[2]] {
		t.Errorf("kept %v, want a (read again) and c, b let go", kept)
	}
}

// A line longer than MaxLine is skipped and counted, never held whole.
func TestALongLineIsSkippedAndCounted(t *testing.T) {
	var b bytes.Buffer
	b.WriteString(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"`)
	b.Write(bytes.Repeat([]byte("x"), MaxLine+10))
	b.WriteString("\"}}\n")
	b.WriteString(`{"type":"user","timestamp":"2026-10-21T12:01:00Z","message":{"role":"user","content":"after"}}` + "\n")
	p := NewParser("x")
	if err := p.Feed(&b); err != nil {
		t.Fatal(err)
	}
	f := p.File()
	if f.Long != 1 || f.Lines != 1 || p.Pending() != 0 {
		t.Errorf("long %d, lines %d, pending %d", f.Long, f.Lines, p.Pending())
	}
}

func TestMCPNamesSplitIntoServerAndTool(t *testing.T) {
	for name, want := range map[string][2]string{
		"mcp__github__search_repositories":    {"github", "search_repositories"},
		"mcp__plugin_acme_jira__create_issue": {"plugin_acme_jira", "create_issue"},
	} {
		if s, tool, ok := MCPName(name); !ok || s != want[0] || tool != want[1] {
			t.Errorf("%s: %s %s %v", name, s, tool, ok)
		}
	}
	for _, name := range []string{"Bash", "mcp__github", "mcp____x", "mcp__x__"} {
		if _, _, ok := MCPName(name); ok {
			t.Errorf("%s split", name)
		}
	}
	if cut("héllo", 2) != "h" || cut("abc", 5) != "abc" {
		t.Error("cut")
	}
}

// B-351: a working folder whose name, made dashes, runs past 200
// characters is kept under its first 200, a dash and the path's hash in
// base 36, as Claude names it; a short one is the whole name.
//
// What it costs when this fails: skein finds no transcript for a session
// in a deep folder, calls its conversation gone, and starts an adopted or
// crashed agent fresh, its conversation lost (third live trial).
func TestALongFoldersTranscriptsAreWhereClaudeKeepsThem(t *testing.T) {
	long := "/home/user/" + strings.Repeat("work/", 40) + "acme/agents/builder-1"
	want := "-home-user-" + strings.Repeat("work-", 37) + "work-8uj9ow" // Java hashCode, base 36
	if got := filepath.Base(Dir("/h", long)); got != want {
		t.Errorf("long:\n%s\nwant:\n%s", got, want)
	}
	if got := filepath.Base(Dir("/h", "/w/acme/hub")); got != "-w-acme-hub" {
		t.Errorf("short: %s", got)
	}
}

// The mode a session runs in is the newest prompt line's: a session the
// person switched to bypassPermissions says so on its next prompt, and a
// subagent's line or a reply says nothing of the session's own (G-451).
//
// What it costs when this fails: the hub's mode read as the mode it started
// in, and a held-message warning that is wrong either way.
func TestTheSessionsModeIsItsNewestPromptLines(t *testing.T) {
	lines := strings.Join([]string{
		`{"type":"user","timestamp":"2026-10-21T12:00:00Z","sessionId":"s","permissionMode":"acceptEdits","message":{"role":"user","content":"hello"}}`,
		`{"type":"user","timestamp":"2026-10-21T12:05:00Z","sessionId":"s","permissionMode":"bypassPermissions","message":{"role":"user","content":"go on"}}`,
		`{"type":"user","timestamp":"2026-10-21T12:06:00Z","sessionId":"s","isSidechain":true,"permissionMode":"plan","message":{"role":"user","content":"sub"}}`,
		`{"type":"assistant","timestamp":"2026-10-21T12:07:00Z","sessionId":"s","permissionMode":"default","message":{"id":"m","role":"assistant","content":[]}}`,
	}, "\n") + "\n"
	p := NewParser("s.jsonl")
	if err := p.Feed(strings.NewReader(lines)); err != nil {
		t.Fatal(err)
	}
	f := p.File()
	if f.Mode != "bypassPermissions" || !f.ModeAt.Equal(at("2026-10-21T12:05:00Z")) {
		t.Errorf("mode %q at %v", f.Mode, f.ModeAt)
	}
	p = NewParser("none.jsonl")
	_ = p.Feed(strings.NewReader(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"x"}}` + "\n"))
	if m := p.File().Mode; m != "" {
		t.Errorf("a transcript with no mode read as %q", m)
	}
}

// A call is in flight only while nothing came after it: one whose result
// was never written, then a reply and a new prompt, is no longer the
// session's current step, and a reply's lines count as one beat however
// many there are (B-475).
//
// What it costs when this fails: the view says an agent has run one Bash
// command for five hours, the call it was interrupted in.
func TestACallTheThreadMovedOnFromIsNotInFlight(t *testing.T) {
	ln := func(typ, ts, content string) string {
		return `{"sessionId":"s","type":"` + typ + `","timestamp":"` + ts + `","message":` + content + "}\n"
	}
	use := func(id, msg, cmd string) string {
		return `{"id":"` + msg + `","model":"claude-opus-5-5","role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"` + cmd + `"}}]}`
	}
	prompt := func(id, ts, text string) string {
		return `{"sessionId":"s","promptId":"` + id + `","type":"user","timestamp":"` + ts + `","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	stale := prompt("p1", "2026-10-21T13:00:00Z", "run the tests") +
		ln("assistant", "2026-10-21T13:00:05Z", use("toolu_a", "msg_1", "go test ./...")) +
		prompt("p2", "2026-10-21T13:10:00Z", "carry on") +
		ln("assistant", "2026-10-21T13:10:05Z", `{"id":"msg_2","model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"Carrying on."}]}`) +
		ln("assistant", "2026-10-21T13:10:06Z", `{"id":"msg_2","model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"Still msg_2."}]}`)
	p := NewParser("s.jsonl")
	if err := p.Feed(strings.NewReader(stale)); err != nil {
		t.Fatal(err)
	}
	f := p.File()
	if f.Open != nil {
		t.Errorf("the call the thread moved on from is in flight: %+v", f.Open)
	}
	if m := f.Minutes[at("2026-10-21T13:10:00Z").Unix()/60]; m == nil || m.Replies != 1 || m.Turns != 1 {
		t.Errorf("13:10: %+v, want 1 reply over two lines and 1 turn", m)
	}
	if m := f.Minutes[at("2026-10-21T13:00:00Z").Unix()/60]; m == nil || m.Replies != 1 || m.Tools != 1 {
		t.Errorf("13:00: %+v, want 1 reply and 1 tool call", m)
	}
	if err := p.Feed(strings.NewReader(ln("assistant", "2026-10-21T13:11:00Z", use("toolu_b", "msg_3", "make check")))); err != nil {
		t.Fatal(err)
	}
	if f := p.File(); f.Open == nil || f.Open.ID != "toolu_b" {
		t.Errorf("the newest call, with nothing after it, is not in flight: %+v", f.Open)
	}
}

// A command is read past a leading env, whose unsets were often all of its
// 120 characters, and a cut one ends with "…" (B-538).
//
// What it costs when this fails: the Background tab lists
// "env -u XDG_STATE_HOME -u XDG_DATA_HOME … -u SKE" and never the command.
func TestACommandIsReadPastItsEnv(t *testing.T) {
	long := "make verify " + strings.Repeat("x", 200)
	cases := map[string]string{
		"env -u XDG_STATE_HOME -u TMPDIR -uSKEIN_AGENT FOO=1 make check\nmore": "make check",
		"env -i PATH=/bin go test ./...":                                       "go test ./...",
		"env":                                                                  "env",
		"env -u HOME":                                                          "env -u HOME",
		"npm test":                                                             "npm test",
		"S=/private/tmp/x; node $S/run.mjs":                                    "node $S/run.mjs",
		"G=1 R=~/w go test ./...":                                              "go test ./...",
		"R=~/a; S=/b && make check":                                            "make check",
		`S="a b" make`:                                                         `S="a b" make`,
		"X=1":                                                                  "X=1",
		"a==b":                                                                 "a==b",
	}
	for in, want := range cases {
		if got := command(in); got != want {
			t.Errorf("command(%q) = %q, want %q", in, got, want)
		}
	}
	got := command("env -u TMPDIR " + long)
	if !strings.HasPrefix(got, "make verify x") || !strings.HasSuffix(got, "…") || len(got) > MaxTarget {
		t.Errorf("a long command reads %q (%d bytes)", got, len(got))
	}
}

// #298: a minute counts what the index's rows count, so a view started
// again reads from rows the minutes it read cold. A reply's output is its
// largest line's; an API error, or a line with no message id, is no reply
// and sets no context; a turn is a prompt with a new prompt id, so a local
// command and an interrupt are none; a cache write is its split's parts.
//
// What it costs when this fails: a view started again shows other tokens
// and turns than the one before it, from the same file.
func TestAMinuteCountsWhatItsRowsCount(t *testing.T) {
	b := `{"promptId":"p1","type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"go"}}
{"type":"assistant","timestamp":"2026-10-21T12:00:01Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":2,"cache_creation_input_tokens":99,"cache_creation":{"ephemeral_5m_input_tokens":4,"ephemeral_1h_input_tokens":5}},"content":[{"type":"text","text":"a"}]}}
{"type":"assistant","timestamp":"2026-10-21T12:00:02Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":40},"content":[{"type":"text","text":"b"}]}}
{"type":"assistant","timestamp":"2026-10-21T12:00:03Z","isApiErrorMessage":true,"message":{"id":"e1","model":"<synthetic>","usage":{"input_tokens":0},"content":[{"type":"text","text":"API Error"}]}}
{"type":"assistant","timestamp":"2026-10-21T12:00:04Z","message":{"model":"claude-opus-5-5","usage":{"input_tokens":7},"content":[{"type":"text","text":"no id"}]}}
{"promptId":"p1","type":"user","timestamp":"2026-10-21T12:00:05Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}
{"type":"user","timestamp":"2026-10-21T12:00:06Z","message":{"role":"user","content":"<command-name>/clear</command-name>"}}
`
	p := NewParser("s.jsonl")
	if err := p.Feed(strings.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	m := p.File().Minutes[at("2026-10-21T12:00:00Z").Unix()/60]
	want := Minute{Turns: 1, Replies: 1, Tokens: Tokens{Input: 3, Output: 40, CacheWrite: 9}, Context: 12, HasContext: true}
	if m == nil || *m != want {
		t.Errorf("the minute: %+v, want %+v", m, want)
	}
}

// #298: past 2,000 sends the oldest is dropped, and a send still waiting
// for its result moves down with the rest, so its result lands on it and
// not on the send after it.
//
// What it costs when this fails: a long session's view shows a message as
// delivered that failed, with another's message id.
func TestASendPastTheWindowKeepsItsOwnResult(t *testing.T) {
	var b strings.Builder
	send := func(i int) {
		fmt.Fprintf(&b, `{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"id":"m%d","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"s%d","name":"SendMessage","input":{"to":"hub","message":"n%d"}}]}}`+"\n", i, i, i)
	}
	for i := range MaxMessages + 1 {
		send(i)
	}
	fmt.Fprintf(&b, `{"type":"user","timestamp":"2026-10-21T12:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"s%d","content":"ok"}]},"toolUseResult":{"success":true,"msg_id":"id-%d"}}`+"\n", MaxMessages-1, MaxMessages-1)
	p := NewParser("s.jsonl")
	if err := p.Feed(strings.NewReader(b.String())); err != nil {
		t.Fatal(err)
	}
	f := p.File()
	got, next := f.Sent[len(f.Sent)-2], f.Sent[len(f.Sent)-1]
	if got.MsgID != fmt.Sprintf("id-%d", MaxMessages-1) || got.OK == nil || next.OK != nil {
		t.Errorf("the result went to %+v, the send after it is %+v", got, next)
	}
}

// A tool call's work, the steps copied and the pending calls walked, is at
// most a step on average, at the end of a huge transcript as at its start (#774, B-557): the
// window of steps slides in a buffer, and a pending call keeps its number
// when the window moves. The work is counted, never timed.
//
// What it costs when this fails: a 738 MB transcript reads at 3 MB/s by its
// end, and the index falls behind the sessions it reads.
func TestAToolCallCostsTheSameAtTheEndOfAHugeTranscriptAsAtTheStart(t *testing.T) {
	p := NewParser("huge.jsonl")
	n := 0
	// calls feeds k tool calls, every third one left without its result, and
	// is the work they took
	calls := func(k int) int {
		var b strings.Builder
		for range k {
			fmt.Fprintf(&b, `{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"id":"m%d","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"u%d","name":"Bash","input":{"command":"true"}}]}}`+"\n", n, n)
			if n%3 != 0 {
				fmt.Fprintf(&b, `{"type":"user","timestamp":"2026-10-21T12:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"u%d","content":"ok"}]}}`+"\n", n)
			}
			n++
		}
		before := p.work
		if err := p.Feed(strings.NewReader(b.String())); err != nil {
			t.Fatal(err)
		}
		return p.work - before
	}
	window := 2 * MaxSteps
	start := calls(window)
	calls(40 * MaxSteps)
	end := calls(window)
	// at most a step per call, on average, at either end: the window is copied
	// once per MaxSteps calls, and no pending call is walked
	if start > window || end > window {
		t.Errorf("%d calls took %d at the start and %d at the end, over one a call: a call's work grows with the transcript", window, start, end)
	}
	if f := p.File(); len(f.Steps) != MaxSteps || f.Steps[MaxSteps-1].ID != fmt.Sprintf("u%d", n-1) || f.Steps[0].ID != fmt.Sprintf("u%d", n-MaxSteps) {
		t.Errorf("the window is %d steps, %s to %s", len(f.Steps), f.Steps[0].ID, f.Steps[len(f.Steps)-1].ID)
	}
	// each result went to its own step, after the window slid 40 times over
	for i, s := range p.File().Steps {
		if k := n - MaxSteps + i; (s.OK != nil) != (k%3 != 0) {
			t.Fatalf("step %s has OK %v: a result went to another step", s.ID, s.OK)
		}
	}
}

// A model call's Endpoint is the region its transcript line names,
// message.usage.inference_geo, as it is written, and none where the line
// names none, an empty one or a null: never a default host, since the
// model endpoint is no edge skein may guess (7.8). A parser resumed at any
// line hands on the same.
//
// What it costs when this fails: api_calls.endpoint says every call was
// served from a host skein made up, and a profile pinned to a region reads
// a fill as a fact.
func TestEndpointWhereItIsNamed(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("testdata", "endpoint.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"msg_global": "global", "msg_us": "us", "msg_none": "", "msg_empty": "", "msg_null": ""}
	check := func(how string, calls map[string]fact.Call) {
		t.Helper()
		if len(calls) != len(want) {
			t.Errorf("%s: %d calls, want %d: %+v", how, len(calls), len(want), calls)
		}
		for id, e := range want {
			c, ok := calls[id]
			if !ok {
				t.Errorf("%s: no call %s", how, id)
				continue
			}
			if c.Endpoint != e {
				t.Errorf("%s: call %s has the endpoint %q, want %q", how, id, c.Endpoint, e)
			}
		}
	}
	check("read whole", fold(emitted(b)).Calls)
	for n := range bytes.Count(b, []byte("\n")) {
		at := 0
		for range n {
			at += bytes.IndexByte(b[at:], '\n') + 1
		}
		head, tail := split(t, b, at)
		check(fmt.Sprintf("resumed at byte %d", at), fold(head, tail).Calls)
	}
}
