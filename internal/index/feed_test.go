package index_test

// The index fed by the transcript cache, end to end. An external test, so
// it reaches the index only through its API, as the view does.

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/fact"
	kpaths "github.com/birdtable/skein/internal/kernel/paths"
)

var t0 = time.Date(2026, 10, 21, 13, 0, 0, 0, time.UTC)

func opened(t *testing.T, dir string) *index.Index {
	t.Helper()
	x, err := index.Open(context.Background(), dir, index.Options{Machine: "box", Format: transcript.CheckpointVersion,
		Steps: transcript.MaxSteps, Messages: transcript.MaxMessages, Now: func() time.Time { return t0 }, ReadTimeout: index.TestReadTimeout})
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// copied is the transcript fixture at src written at dst, its folders made.
func copied(t *testing.T, src, dst string) []byte {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

// settled is f with its MCP calls in one order, and every message's text
// read, as a route reads the one it shows.
func settled(f *transcript.File) *transcript.File {
	for i, s := range f.Sent {
		f.Sent[i].Text, _ = transcript.SentText(f, s)
	}
	for i, r := range f.Received {
		f.Received[i].Text, _ = transcript.ReceivedText(f, r)
	}
	sort.Slice(f.MCP, func(i, j int) bool {
		return f.MCP[i].Hour.Before(f.MCP[j].Hour) || f.MCP[i].Hour.Equal(f.MCP[j].Hour) && f.MCP[i].Server+f.MCP[i].Tool < f.MCP[j].Server+f.MCP[j].Tool
	})
	return f
}

// A second cold start parses no transcript byte
// the first one parsed, and reads what it would have read whole. A line
// written since is all it parses.
//
// What it costs when this fails: every view and every status started
// again parses every agent's whole history, 4.3 GB on one busy
// machine.
func TestASecondColdStartParsesNoByteTheFirstDid(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	src := copied(t, "../adapters/runtime/claude/transcript/testdata/hub.jsonl", path)
	// Flush returns once a round its timer started is done too, and the
	// health is read after Close: a round lost to a timer racing Close, or
	// a read past its deadline, is a failure here, not a parse from 0
	// (a flake under load).
	read := func() (*transcript.File, int64) {
		x := opened(t, state)
		c := transcript.NewCache().WithStore(x.Feeder())
		f, err := c.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		x.Flush()
		x.Close()
		if h := x.Health(); h.Last != nil {
			t.Fatalf("the index: %+v", h)
		}
		return settled(f), c.Parsed()
	}
	first, n := read()
	if n != int64(len(src)) {
		t.Fatalf("the first start parsed %d bytes of %d", n, len(src))
	}
	second, n := read()
	if n != 0 || !reflect.DeepEqual(first, second) {
		t.Errorf("the second start parsed %d bytes, and read the same: %v", n, reflect.DeepEqual(first, second))
	}
	more := []byte(`{"type":"user","timestamp":"2026-10-21T13:00:00Z","message":{"role":"user","content":"again"}}` + "\n")
	af, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // the test's own
	if err != nil {
		t.Fatal(err)
	}
	_, _ = af.Write(more)
	_ = af.Close()
	third, n := read()
	whole := transcript.NewParser(path)
	_ = whole.Feed(bytes.NewReader(append(src, more...))) //nolint:errcheck // a bytes.Reader does not fail
	if n != int64(len(more)) || !reflect.DeepEqual(third, settled(whole.File())) {
		t.Errorf("after a line was written the third start parsed %d bytes, want %d, and read the whole: %v", n, len(more), reflect.DeepEqual(third, settled(whole.File())))
	}
}

// Over the fixtures, a session's calls and its subagents',
// summed per model, are Claude's own totals; and every kind of fact the
// index design lists is written, none refused.
//
// What it costs when this fails: the investigation's sums disagree with
// what Claude billed, from a parser that counts a call twice or not at all.
//
// Live, Claude's cost-state line counts only its own process's calls since
// its startTime, and calls the transcript never writes, so the sums agree
// over fixtures and not over a resumed session.
func TestCallsSumToClaudesTotalsOverTheFixtures(t *testing.T) {
	t.Parallel()
	state, home := t.TempDir(), t.TempDir()
	const s = "7c1d2e3f-4a5b-4c6d-8e9f-0a1b2c3d4e5f"
	folder := filepath.Join(home, "projects", "-acme")
	main := filepath.Join(folder, s+".jsonl")
	sub := filepath.Join(folder, s, "subagents", "agent-a1.jsonl")
	copied(t, "../adapters/runtime/claude/transcript/testdata/facts.jsonl", main)
	copied(t, "../adapters/runtime/claude/transcript/testdata/facts/subagents/agent-a1.jsonl", sub)
	x := opened(t, state)
	c := transcript.NewCache().WithStore(x.Feeder())
	for _, p := range []string{sub, main} {
		if _, err := c.Read(p); err != nil {
			t.Fatal(err)
		}
	}
	x.Close()
	if h := x.Health(); h.Failed+h.Locked+h.Busy+h.State > 0 || h.Commits != 1 {
		t.Fatalf("the index: %+v", h)
	}
	db := index.Raw(t, state)
	rows, err := db.QueryContext(context.Background(), `
SELECT t.model, t.tokens_in, t.tokens_out, t.thinking, t.cache_read, t.cache_write,
       sum(c.tokens_in), sum(c.tokens_out), sum(c.thinking_out), sum(c.cache_read), sum(c.cache_5m + c.cache_1h)
  FROM session_totals t
  JOIN sessions s ON s.id = t.session_id OR s.parent_session_id = t.session_id
  JOIN calls c ON c.session_id = s.id AND c.model = t.model
 WHERE t.session_id = ? GROUP BY t.model ORDER BY t.model`, s)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	models := 0
	for rows.Next() {
		var model string
		var want, got [5]int64
		if err := rows.Scan(&model, &want[0], &want[1], &want[2], &want[3], &want[4], &got[0], &got[1], &got[2], &got[3], &got[4]); err != nil {
			t.Fatal(err)
		}
		models++
		if got != want {
			t.Errorf("%s: the calls sum to %v, Claude's totals are %v (in, out, thinking, cache read, cache write)", model, got, want)
		}
	}
	if models != 3 {
		t.Errorf("%d models summed, want 3", models)
	}
	for q, want := range map[string]int{
		"SELECT count(*) FROM sessions": 2,
		"SELECT count(*) FROM sessions WHERE kind = 'subagent' AND parent_session_id IS NOT NULL": 1,
		"SELECT count(*) FROM calls":                                   7,
		"SELECT count(*) FROM actions":                                 5,
		"SELECT count(*) FROM actions WHERE ok = 0":                    1,
		"SELECT count(*) FROM actions WHERE spawned_session_id = 'a1'": 1,
		"SELECT count(*) FROM prompts":                                 2,
		"SELECT count(*) FROM calls WHERE prompt_id IS NOT NULL":       5,
		"SELECT count(*) FROM messages":                                1,
		"SELECT count(*) FROM failures WHERE kind = 'rate_limit'":      1,
		"SELECT count(*) FROM compactions WHERE pre_tokens = 160000":   1,
		"SELECT count(*) FROM prs":                                     1,
		"SELECT count(*) FROM work WHERE ticket = 'acme/skein#7'":      1,
		"SELECT count(*) FROM pragma_foreign_key_check":                0,
		"SELECT (SELECT count(*) FROM (SELECT * FROM minutes_v EXCEPT SELECT * FROM minutes)) + (SELECT count(*) FROM (SELECT * FROM minutes EXCEPT SELECT * FROM minutes_v))": 0,
		"SELECT count(*) FROM minutes": 8,
	} {
		var n int
		if err := db.QueryRowContext(context.Background(), q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
}

// fromStart is a store that never resumes: each read parses the file from
// byte 0 and notes every fact again, as a file over the state cap is.
type fromStart struct{ *index.Feeder }

func (fromStart) Resume(context.Context, fact.FileID) (fact.Held, bool, error) {
	return fact.Held{}, false, nil
}

// rowsOf is every fact row the index holds, one string a row, sorted.
func rowsOf(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var out []string
	for _, table := range []string{"sessions", "session_totals", "prompts", "calls", "actions", "messages",
		"compactions", "failures", "work", "prs", "minutes", "received", "backgrounds", "starts"} {
		rows, err := db.QueryContext(context.Background(), "SELECT * FROM "+table) //nolint:gosec // the test's own table names
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			v, p := make([]any, len(cols)), make([]any, len(cols))
			for i := range v {
				p[i] = &v[i]
			}
			if err := rows.Scan(p...); err != nil {
				t.Fatal(err)
			}
			out = append(out, table+fmt.Sprint(v...))
		}
		_ = rows.Close()
	}
	sort.Strings(out)
	return out
}

// A transcript that grew and is read again from byte 0 writes every
// fact again over the rows the first read left, and changes none of them. Its work holds
// two tickets in turn: the first closed where the second began, the
// second open.
//
// What it costs when this fails: each process start rewrites a long
// session's work, closing the ticket it is on at an older ticket's time,
// so the investigation says nobody is on it.
func TestAFileReadAgainFromItsStartChangesNoRow(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	path := filepath.Join(t.TempDir(), "-acme", "7c1d2e3f-4a5b-4c6d-8e9f-0a1b2c3d4e5f.jsonl")
	b := copied(t, "../adapters/runtime/claude/transcript/testdata/facts.jsonl", path)
	b = append(b, `{"type": "pr-link", "sessionId": "7c1d2e3f-4a5b-4c6d-8e9f-0a1b2c3d4e5f", "prNumber": 8, "prUrl": "https://example.com/acme/skein/pull/8", "prRepository": "acme/skein", "timestamp": "2026-10-21T12:05:00.000Z"}`+"\n"...)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	read := func() []string {
		x := opened(t, state)
		c := transcript.NewCache().WithStore(fromStart{x.Feeder()})
		if _, err := c.Read(path); err != nil {
			t.Fatal(err)
		}
		x.Close()
		if h := x.Health(); h.Commits != 1 || h.Last != nil {
			t.Fatalf("the index: %+v", h)
		}
		return rowsOf(t, index.Raw(t, state))
	}
	first := read()
	// a line that says no fact, so the file grew and is moved again
	if err := os.WriteFile(path, append(b, `{"type": "summary", "summary": "a title", "leafUuid": "y"}`+"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	again := read()
	if !reflect.DeepEqual(first, again) {
		t.Errorf("read again from 0, the rows changed:\n first %q\n again %q", first, again)
	}
	db := index.Raw(t, state)
	for q, want := range map[string]int{
		"SELECT count(*) FROM work": 2,
		"SELECT count(*) FROM work WHERE ticket = 'acme/skein#7' AND to_at = (SELECT from_at FROM work WHERE ticket = 'acme/skein#8')": 1,
		"SELECT count(*) FROM work WHERE ticket = 'acme/skein#8' AND to_at IS NULL":                                                    1,
	} {
		var n int
		if err := db.QueryRowContext(context.Background(), q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
}

// Every free text 2.1 keeps, a send's to and label, a
// sender's name, a background's command or description, is written
// through redact. A secret-shaped value in each comes out redacted, and
// is in no row.
//
// What it costs when this fails: the index, a file nobody reads, holds a
// token someone pasted into a message's label or a background command.
func TestEveryFreeTextColumnIsRedacted(t *testing.T) {
	t.Parallel()
	secret := "AKIA" + strings.Repeat("Q", 16) // built here, so no scanner finds a key in the source
	const sid = `"sessionId": "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a"`
	lines := []string{
		`{"type": "assistant", ` + sid + `, "timestamp": "2026-10-21T12:00:00Z", "message": {"id": "m1", "role": "assistant", "model": "claude-x", "content": [` +
			`{"type": "tool_use", "id": "t1", "name": "SendMessage", "input": {"to": "hub ` + secret + `", "summary": "key ` + secret + `", "message": "the plan"}},` +
			`{"type": "tool_use", "id": "t2", "name": "Bash", "input": {"command": "aws --key ` + secret + ` s3 ls", "run_in_background": true}},` +
			`{"type": "tool_use", "id": "t3", "name": "Agent", "input": {"subagent_type": "Explore", "description": "use ` + secret + `"}}]}}`,
		`{"type": "user", ` + sid + `, "timestamp": "2026-10-21T12:00:01Z", "toolUseResult": {"msg_id": "m-1", "success": true}, "message": {"role": "user", "content": [{"type": "tool_result", "tool_use_id": "t1", "content": "sent"}]}}`,
		`{"type": "user", ` + sid + `, "timestamp": "2026-10-21T12:01:00Z", "origin": {"kind": "peer", "name": "builder-2 ` + secret + `", "body": "a note", "msg_id": "m2"}, "message": {"role": "user", "content": "a note"}}`,
		`{"type": "user", ` + sid + `, "timestamp": "2026-10-21T12:02:00Z", "message": {"role": "user", "content": "<cross-session-message from=\"hub ` + secret + `\">hi</cross-session-message>"}}`,
	}
	state := t.TempDir()
	path := filepath.Join(t.TempDir(), "-acme", "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	x := opened(t, state)
	if _, err := transcript.NewCache().WithStore(x.Feeder()).Read(path); err != nil {
		t.Fatal(err)
	}
	x.Close()
	if h := x.Health(); h.Last != nil {
		t.Fatalf("the index: %+v", h)
	}
	db := index.Raw(t, state)
	const shown = "[redacted: aws-access-token]"
	for q, want := range map[string]int{
		"SELECT count(*) FROM messages WHERE to_name = 'hub " + shown + "' AND summary = 'key " + shown + "' AND msg_id = 'm-1' AND ok = 1": 1,
		"SELECT count(*) FROM received WHERE from_name = 'builder-2 " + shown + "' AND msg_id = 'm2'":                                       1,
		"SELECT count(*) FROM received WHERE from_name = 'hub " + shown + "'":                                                               1,
		"SELECT count(*) FROM backgrounds WHERE kind = 'shell' AND what = 'aws --key " + shown + " s3 ls'":                                  1,
		"SELECT count(*) FROM backgrounds WHERE kind = 'subagent' AND what = 'Explore: use " + shown + "'":                                  1,
	} {
		var n int
		if err := db.QueryRowContext(context.Background(), q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	for _, row := range rowsOf(t, db) {
		if strings.Contains(row, secret) {
			t.Errorf("a row holds the secret: %s", row)
		}
	}
}

// startedTwice is the files at paths read by a view's cache over the
// index in state, then by a second one, as a view started again reads
// them: each File, by path, and the bytes the second parsed.
func startedTwice(t *testing.T, state string, paths []string) (cold, again map[string]*transcript.File, parsed int64) {
	t.Helper()
	read := func() (map[string]*transcript.File, int64) {
		x := opened(t, state)
		c := transcript.NewCache().WithStore(x.Feeder())
		files := map[string]*transcript.File{}
		for _, p := range paths {
			f, err := c.Read(p)
			if err != nil {
				t.Fatal(err)
			}
			files[p] = settled(f)
		}
		x.Flush()
		x.Close()
		if h := x.Health(); h.Last != nil || h.State > 0 {
			t.Fatalf("the index: %+v", h)
		}
		return files, c.Parsed()
	}
	cold, _ = read()
	again, parsed = read()
	return cold, again, parsed
}

// Over every fixture, a view started again reads the File
// of what the index already holds from its rows, and it is the File the
// first view read from the transcript: its minutes, steps, messages both
// ways, background work, MCP calls, compactions and starts. A view reads
// the view's fixture agents into one index, as it reads any project's, and a second
// reads it again: two opens of the index for the five, not two each
// (sixteen opens took 6.7 s under race). The parser's two
// fixtures each have an index of their own, since both name toolu_1, and
// the index takes a tool call's id as Claude's are, unique.
//
// What it costs when this fails: a view started again shows other counts,
// steps or messages than the one before it, from the same files.
func TestAViewStartedAgainReadsFromRowsWhatItReadCold(t *testing.T) {
	t.Parallel()
	mains, _ := filepath.Glob("../view/read/testdata/claude/projects/*/*.jsonl")
	subs, _ := filepath.Glob("../view/read/testdata/claude/projects/*/*/subagents/*.jsonl")
	// hub.jsonl alone is TestASecondColdStartParsesNoByteTheFirstDid's, which
	// reads it twice and then a line more
	groups := [][]string{append(mains, subs...),
		{"../adapters/runtime/claude/transcript/testdata/facts.jsonl", "../adapters/runtime/claude/transcript/testdata/facts/subagents/agent-a1.jsonl"}}
	if n := len(groups[0]); n < 5 {
		t.Fatalf("the view's fixture agents are %d transcripts", n)
	}
	for _, srcs := range groups {
		var copies []string
		for _, src := range srcs {
			path := filepath.Join(t.TempDir(), filepath.Base(src)) // a folder each: two are agent-a1.jsonl
			copied(t, src, path)
			copies = append(copies, path)
		}
		cold, again, n := startedTwice(t, t.TempDir(), copies)
		if n != 0 {
			t.Errorf("%v: started again it parsed %d bytes", srcs, n)
		}
		for i, path := range copies {
			if !reflect.DeepEqual(cold[path], again[path]) {
				t.Errorf("%s: started again it read\n%+v\nwhere cold it read\n%+v", srcs[i], again[path], cold[path])
			}
		}
	}
}

// A session read once is read on from its checkpoint by the
// next process: the second round parses only the lines written since, and
// reads the File a whole read gives. The session is a counted 40 turns,
// 30 of them written before the first round and 10 after; what the parser
// keeps past its windows is the parser's own tests' (transcript, and
// TestAStateOverItsCapIsDroppedAndTheFileReadAgain for the cap).
//
// What it costs when this fails: each view started again parses the
// agents' largest transcripts whole before its first answer.
func TestALongSessionIsReadOnFromItsCheckpoint(t *testing.T) {
	t.Parallel()
	const before, after = 30, 10
	head, tail := turns(0, before), turns(before, before+after)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, head, 0o600); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	read := func() (*transcript.File, int64) {
		x := opened(t, state)
		c := transcript.NewCache().WithStore(x.Feeder())
		f, err := c.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		x.Flush()
		x.Close()
		if h := x.Health(); h.Last != nil || h.State > 0 {
			t.Fatalf("the index: %+v", h)
		}
		return settled(f), c.Parsed()
	}
	if _, n := read(); n != int64(len(head)) {
		t.Fatalf("the first round parsed %d bytes of %d", n, len(head))
	}
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.Write(tail); err != nil {
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
	again, n := read()
	if n != int64(len(tail)) {
		t.Errorf("the second round parsed %d bytes, want the %d of the %d lines written since", n, len(tail), bytes.Count(tail, []byte("\n")))
	}
	whole, err := transcript.NewCache().Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if cold := settled(whole); !reflect.DeepEqual(cold, again) {
		t.Errorf("read on from its checkpoint it read another File: %d minutes, %d steps, %d sent, where whole %d, %d, %d",
			len(again.Minutes), len(again.Steps), len(again.Sent), len(cold.Minutes), len(cold.Steps), len(cold.Sent))
	}
	if len(again.Minutes) != before+after || len(again.Sent) != before+after {
		t.Errorf("read on: %d minutes and %d sent, want %d of each", len(again.Minutes), len(again.Sent), before+after)
	}
}

// turns is a session's turns from to to, a minute each: a prompt, a send
// and a shell call, the send's result after the next turn's prompt, so a
// send is pending across a round's end, and the shell's.
func turns(from, to int) []byte {
	var b bytes.Buffer
	ts := func(i, s int) string {
		return t0.Add(time.Duration(i)*time.Minute + time.Duration(s)*time.Second).Format(time.RFC3339)
	}
	for i := from; i < to; i++ {
		p := fmt.Sprintf("prompt-%04d", i)
		fmt.Fprintf(&b, `{"sessionId":"s1","promptId":%q,"type":"user","timestamp":%q,"permissionMode":"bypassPermissions","message":{"role":"user","content":"go on"}}`+"\n", p, ts(i, 0))
		fmt.Fprintf(&b, `{"sessionId":"s1","type":"assistant","timestamp":%q,"message":{"id":"msg-%d","model":"claude-opus-5-5","role":"assistant",`+
			`"usage":{"input_tokens":3,"output_tokens":%d,"cache_read_input_tokens":%d},"content":[`+
			`{"type":"tool_use","id":"send-%d","name":"SendMessage","input":{"to":"builder-2","summary":"step %d","message":"note %d"}},`+
			`{"type":"tool_use","id":"bash-%d","name":"Bash","input":{"command":"go test ./internal/x%d"}}]}}`+"\n", ts(i, 5), i, 10+i%7, 1000+i, i, i, i, i, i)
		if i > 0 {
			fmt.Fprintf(&b, `{"sessionId":"s1","promptId":%q,"type":"user","timestamp":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"send-%d","content":"sent"}]},"toolUseResult":{"success":true,"msg_id":"m-%d"}}`+"\n", p, ts(i, 8), i-1, i-1)
		}
		fmt.Fprintf(&b, `{"sessionId":"s1","promptId":%q,"type":"user","timestamp":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"bash-%d","content":"ok","is_error":%t}]}}`+"\n", p, ts(i, 9), i, i%11 == 0)
	}
	return b.Bytes()
}

// The calls of a session skein run started for a
// ticket are that ticket's, through call_ticket_v, and a pull request it
// opens later for another does not take them: a call has one ticket, the
// best of the work rows open at its time, dispatch first. A session with
// only its pull request's row is that one's from the line on.
//
// What it costs when this fails: a run's spend is on no ticket, or a
// ticket's cost counts each call twice.
func TestADispatchedRunsCallsAreItsTicketsOnce(t *testing.T) {
	t.Parallel()
	const run, other = "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a", "6c1f9b63-7a2e-4d5f-8b88-2a3f4e5d6c7b"
	call := func(s, id string, at time.Time) string {
		return fmt.Sprintf(`{"sessionId":%q,"type":"assistant","timestamp":%q,"message":{"id":%q,"model":"claude-opus-5-5","role":"assistant",`+
			`"usage":{"input_tokens":3,"output_tokens":5},"content":[{"type":"text","text":"ok"}]}}`, s, at.Format(time.RFC3339), id)
	}
	link := func(s string, n int, at time.Time) string {
		return fmt.Sprintf(`{"type":"pr-link","sessionId":%q,"prNumber":%d,"prUrl":"https://example.com/acme/skein/pull/%d","prRepository":"acme/skein","timestamp":%q}`,
			s, n, n, at.Format(time.RFC3339))
	}
	dir := t.TempDir()
	files := map[string][]string{
		run:   {call(run, "m1", t0.Add(time.Minute)), link(run, 99, t0.Add(2*time.Minute)), call(run, "m2", t0.Add(3*time.Minute))},
		other: {call(other, "m3", t0.Add(time.Minute)), link(other, 98, t0.Add(2*time.Minute)), call(other, "m4", t0.Add(3*time.Minute))},
	}
	var paths []string
	for s, lines := range files {
		path := filepath.Join(dir, "-acme", s+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	lg := filepath.Join(dir, ledger.FileName)
	if err := os.WriteFile(lg, []byte(fmt.Sprintf(`{"schema":1,"at":%q,"project":"acme","agent":"builder-1a2b","action":"started","reason":"run","by":"hub","session":%q,"ticket":"acme/skein#14"}`+"\n",
		t0.Format(time.RFC3339), run)), 0o600); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	x := opened(t, state)
	if err := ledger.Feed(context.Background(), x.Feeder(), kpaths.Dirs{State: filepath.Dir(lg)}, ""); err != nil {
		t.Fatal(err)
	}
	c := transcript.NewCache().WithStore(x.Feeder())
	for _, p := range paths {
		if _, err := c.Read(p); err != nil {
			t.Fatal(err)
		}
	}
	x.Close()
	if h := x.Health(); h.Last != nil {
		t.Fatalf("the index: %+v", h)
	}
	db := index.Raw(t, state)
	rows, err := db.QueryContext(context.Background(), `SELECT c.id, t.ticket, t.how FROM calls c JOIN call_ticket_v t ON t.call_id = c.id ORDER BY c.id, t.ticket`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var id, ticket, how string
		if err := rows.Scan(&id, &ticket, &how); err != nil {
			t.Fatal(err)
		}
		got = append(got, id+" "+ticket+" "+how)
	}
	want := []string{"m1 acme/skein#14 dispatch", "m2 acme/skein#14 dispatch", "m4 acme/skein#98 pr-link"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("call_ticket_v:\n got %q\nwant %q", got, want)
	}
}

// An agent's NOW line is the work of
// the session the ledger says it runs, from the line's commit to the next
// line, and a call's ticket is the line in effect at its time. A session
// the ledger never named is no agent's, and a NOW line puts nothing on
// it. A line edited is another row, and the one before it stays.
//
// What it costs when this fails: an agent's spend is on the ticket it
// left, or on another agent's, or on none it names.
func TestANowLineIsTheWorkOfTheAgentsSessionUntilTheNext(t *testing.T) {
	t.Parallel()
	const run, other = "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a", "6c1f9b63-7a2e-4d5f-8b88-2a3f4e5d6c7b"
	call := func(s, id string, at time.Time) string {
		return fmt.Sprintf(`{"sessionId":%q,"type":"assistant","timestamp":%q,"message":{"id":%q,"model":"claude-opus-5-5","role":"assistant",`+
			`"usage":{"input_tokens":3,"output_tokens":5},"content":[{"type":"text","text":"ok"}]}}`, s, at.Format(time.RFC3339), id)
	}
	dir := t.TempDir()
	var paths []string
	for s, lines := range map[string][]string{
		run:   {call(run, "m1", t0.Add(2*time.Minute)), call(run, "m2", t0.Add(4*time.Minute))},
		other: {call(other, "m3", t0.Add(2*time.Minute))},
	} {
		path := filepath.Join(dir, "-acme", s+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	lg := filepath.Join(dir, ledger.FileName)
	if err := os.WriteFile(lg, []byte(fmt.Sprintf(`{"schema":1,"at":%q,"project":"acme","agent":"builder-2","action":"started","reason":"declared","by":"hub","session":%q}`+"\n",
		t0.Format(time.RFC3339), run)), 0o600); err != nil {
		t.Fatal(err)
	}
	first, edited := "NOW (builder-2): acme/shop#20, the cache", "NOW (builder-2): #21, the cache's tests"
	logs := runlog.Fake{Repo: "acme/hq", Logs: map[string]string{"docs/runs/2026-10-21.md": "# 2026-10-21\n" + first + "\n"},
		Times: map[string]time.Time{first: t0.Add(time.Minute), edited: t0.Add(3 * time.Minute)}}
	reading := runlog.Reading{Project: "acme", Repo: "acme/hq", Agents: map[string]string{"builder-2": "acme/shop"}, Repos: map[string]string{"shop": "acme/shop"}}

	state := t.TempDir()
	x := opened(t, state)
	if err := ledger.Feed(context.Background(), x.Feeder(), kpaths.Dirs{State: filepath.Dir(lg)}, ""); err != nil {
		t.Fatal(err)
	}
	if err := runlog.FeedLogs(context.Background(), x.Feeder(), logs, reading); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Feeder().Flush(context.Background(), index.Budget{}); err != nil {
		t.Fatal(err)
	}
	logs.Logs["docs/runs/2026-10-21.md"] = "# 2026-10-21\n" + edited + "\n"
	if err := runlog.FeedLogs(context.Background(), x.Feeder(), logs, reading); err != nil {
		t.Fatal(err)
	}
	c := transcript.NewCache().WithStore(x.Feeder())
	for _, p := range paths {
		if _, err := c.Read(p); err != nil {
			t.Fatal(err)
		}
	}
	x.Close()
	if h := x.Health(); h.Last != nil {
		t.Fatalf("the index: %+v", h)
	}
	db := index.Raw(t, state)
	rows, err := db.QueryContext(context.Background(), `SELECT c.id, t.ticket, t.how FROM calls c JOIN call_ticket_v t ON t.call_id = c.id ORDER BY c.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var id, ticket, how string
		if err := rows.Scan(&id, &ticket, &how); err != nil {
			t.Fatal(err)
		}
		got = append(got, id+" "+ticket+" "+how)
	}
	want := []string{"m1 acme/shop#20 now-line", "m2 acme/shop#21 now-line"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("call_ticket_v:\n got %q\nwant %q", got, want)
	}
	// now_work keeps now_work_v's rows, written again by the rounds that
	// moved the line and the session: equal both ways, and not empty.
	var n int
	for _, q := range []string{`SELECT * FROM now_work EXCEPT SELECT * FROM now_work_v`, `SELECT * FROM now_work_v EXCEPT SELECT * FROM now_work`} {
		if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM (`+q+`)`).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows %v", q, n, err)
		}
	}
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM now_work`).Scan(&n); err != nil || n != 2 {
		t.Errorf("now_work: %d rows %v, want the two lines' on the run", n, err)
	}
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM now_lines`).Scan(&n); err != nil || n != 2 {
		t.Errorf("%d NOW lines kept, want both versions: %v", n, err)
	}
}

// A spool day is one source read on from its offset as it grows,
// through a head it outgrows, and the last hook event of a session is
// read back with what came after it, each line once.
//
// What it costs when this fails: an agent's state is read from an old
// event, or every event of a growing day is written again on each feed.
func TestASpoolDayIsReadOnAsItGrowsAndItsLatestEventReadBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "2026-10-21.jsonl")
	add := func(kind, session string, n int, data map[string]any) {
		t.Helper()
		b, err := spool.Encode(spool.Event{V: spool.Version, ID: fmt.Sprint(n), TS: t0.Add(time.Duration(n) * time.Second), Project: "acme",
			Agent: "builder-2", Session: session, Kind: kind, Src: "hook", Data: data})
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the test's own folder
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	x := opened(t, t.TempDir())
	defer x.Close()
	feed := func() index.Written {
		t.Helper()
		if err := spool.Feed(context.Background(), x.Feeder(), dir, t0.Add(-24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		w, err := x.Feeder().Flush(context.Background(), index.Budget{})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	add(spool.SessionStart, "s1", 0, nil)
	add(spool.TurnStart, "s1", 1, nil)
	feed()
	add(spool.Attention, "s1", 2, map[string]any{"why": "permission"})
	for i := range 20 { // past the 1 KB head
		add(spool.ToolAfter, "s1", 3+i, map[string]any{"tool": strings.Repeat("x", 40)})
	}
	add(spool.SessionStart, "s2", 30, nil)
	feed()
	if w := feed(); len(w.Advanced) != 0 {
		t.Errorf("a day read to its end was read again: %+v", w)
	}
	sets := []string{spool.SessionStart, spool.SessionEnd, spool.TurnStart, spool.TurnEnd, spool.TurnError, spool.Attention}
	got, err := x.Read().Latest(context.Background(), index.LatestQuery{Sessions: []string{"s1", "s2"}, Kinds: sets,
		After: []string{spool.ToolBefore, spool.ToolAfter, spool.ToolFailed}})
	if err != nil {
		t.Fatal(err)
	}
	if s1 := got["s1"]; s1.Kind != spool.Attention || s1.Detail != "permission" || !s1.After || got["s2"].Kind != spool.SessionStart || got["s2"].After {
		t.Errorf("latest: %+v", got)
	}
	ev, err := x.Read().Events(context.Background(), index.EventQuery{Session: "s1", From: t0.Add(-time.Hour), To: t0.Add(time.Hour)})
	if err != nil || len(ev) != 23 {
		t.Errorf("%d events of s1's 23 lines: %v", len(ev), err)
	}
}

// G-537: two takes of one script on one UTC day are one row of
// job_nights_v with their waits and holds summed, and the next day's is
// its own; a second feed counts none twice.
//
// What it costs when this fails: the takes are in the ledger and no query
// says how often a script held a slot in a night.
func TestJobTakesAreReadIntoTheNightsView(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	state := t.TempDir()
	d := kpaths.Dirs{State: state}
	for _, h := range []time.Duration{0, time.Hour, 24 * time.Hour} {
		start := t0.Add(h)
		take := ledger.Take{Job: "check", Command: "make check", Start: start, End: start.Add(90 * time.Second), WaitedS: 5}
		if err := ledger.Append(d, ledger.TakeLine("acme", "builder-2", take)); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	x := opened(t, dir)
	defer x.Close()
	for range 2 {
		if err := ledger.Feed(ctx, x.Feeder(), kpaths.Dirs{State: state}, ""); err != nil {
			t.Fatal(err)
		}
		x.Flush()
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, index.File))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, "SELECT night_at, job, command, takes, waited_s, held_s FROM job_nights_v ORDER BY night_at")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var night, takes, waited, held int64
		var job, command string
		if err := rows.Scan(&night, &job, &command, &takes, &waited, &held); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %s %q %d %d %d", time.UnixMilli(night).UTC().Format("2006-01-02 15:04"), job, command, takes, waited, held))
	}
	want := []string{`2026-10-21 00:00 check "make check" 2 10 180`, `2026-10-22 00:00 check "make check" 1 5 90`}
	if err := rows.Err(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("job_nights_v = %q, %v; want %q", got, err, want)
	}
}
