package claudebg

import (
	"testing"
)

// printed is what claude --bg printed on the first start of a login, as
// Claude Code 2.1.354 worded it.
const printed = "Starting background service\u2026\n" +
	"backgrounded \u00b7 b2408302 \u00b7 skein-probe\n" +
	"  claude agents             list sessions\n" +
	"  claude attach b2408302    open in this terminal\n" +
	"  claude logs b2408302      show recent output\n" +
	"  claude stop b2408302      stop this session\n"

// The short id is read from claude's backgrounded line, whatever bytes a
// terminal's encoding made of its dots, and from no other line: a hint
// that names an id, or a line that only mentions the word, names no
// session.
//
// What it costs when this fails: a start's handle names no session, or
// another's, and every close and state after it asks claude about the
// wrong one.
func TestTheBackgroundedLineNamesTheSession(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ out, want string }{
		{printed, "b2408302"},
		{"backgrounded \xb7 b2408302 \xb7 skein-probe\r\n", "b2408302"},
		{"backgrounded ? 0a1b2c3d ? builder-2\n", "0a1b2c3d"},
		{"backgrounded \u00b7 0a1b2c3d", "0a1b2c3d"},
		{"", ""},
		{"  claude stop b2408302      stop this session\n", ""},
		{"not backgrounded \u00b7 b2408302 \u00b7 x\n", ""},
		{"backgrounded \u00b7 builder-2 \u00b7 b2408302\n", ""},
		{"backgrounded \u00b7 b24083020 \u00b7 x\n", ""},
		{"Workspace not trusted. Run `claude` in /w once and accept the trust prompt, then retry.\n", ""},
	} {
		got := ""
		if m := backgrounded.FindSubmatch([]byte(c.out)); m != nil {
			got = string(m[1])
		}
		if got != c.want {
			t.Errorf("%q names %q, want %q", c.out, got, c.want)
		}
	}
}

// claude's list is read in the three shapes it prints: an interactive
// session is not the supervisor's and has no key, a background session
// with a pid is live under its short id, and a stopped one is listed with
// its key and is not live. What is not the array claude prints is an
// error, never an empty list.
//
// What it costs when this fails: a stopped session reads as held, so a
// parked agent is never resumed, or a person's interactive session is
// counted as one the launcher could close.
func TestTheListIsReadInTheShapesClaudePrints(t *testing.T) {
	t.Parallel()
	ss, err := parseList([]byte(`[
		{"pid":4392,"cwd":"D:\\x","kind":"interactive","startedAt":1797904232632,"sessionId":"99f07ea7-6cd3-4316-877c-5f2b3e289986","name":"probe","status":"busy"},
		{"pid":3656,"id":"b2408302","cwd":"D:\\x","kind":"background","startedAt":1797904232700,"sessionId":"b2408302-0a77-437d-a5e7-241d36f209e0","name":"skein-probe","status":"idle","state":"done"},
		{"id":"c3519413","cwd":"D:\\x","kind":"background","startedAt":1797904232800,"sessionId":"c3519413-0a77-437d-a5e7-241d36f209e0","name":"skein-probe","state":"done"},
		{"pid":3700,"cwd":"D:\\y","kind":"background","startedAt":1797904232900,"sessionId":"d4620524-0a77-437d-a5e7-241d36f209e0","name":"no-short-id"}
	]`))
	if err != nil || len(ss) != 4 {
		t.Fatalf("the list: %+v, %v", ss, err)
	}
	for i, want := range []string{"", "b2408302", "c3519413", "d4620524"} {
		if got := ss[i].key(); got != want {
			t.Errorf("session %d has key %q, want %q", i, got, want)
		}
	}
	running := live(ss)
	if len(running) != 2 || running["b2408302"].PID != 3656 || running["d4620524"].PID != 3700 {
		t.Errorf("the live background sessions: %+v, want b2408302 and d4620524", running)
	}
	for _, bad := range []string{"", "Starting background service", `{"sessionId": "not an array`, `{"pid": 1}`} {
		if ss, err := parseList([]byte(bad)); err == nil {
			t.Errorf("%q read as the list %+v", bad, ss)
		}
	}
	if ss, err := parseList([]byte(" []\n")); err != nil || len(ss) != 0 {
		t.Errorf("an empty list: %+v, %v", ss, err)
	}
}

// FuzzParseList holds the two readers of what claude printed to no panic,
// and a key to a word a command line takes or none.
func FuzzParseList(f *testing.F) {
	f.Add([]byte(printed))
	f.Add([]byte(`[{"pid":3656,"id":"b2408302","kind":"background","sessionId":"b2408302-0a77","name":"x"}]`))
	f.Add([]byte(`[{"kind":"background","sessionId":"short"}]`))
	f.Fuzz(func(t *testing.T, out []byte) {
		if m := backgrounded.FindSubmatch(out); m != nil && !safeKey.Match(m[1]) {
			t.Errorf("the backgrounded line of %q names %q, which no command line takes", out, m[1])
		}
		ss, err := parseList(out)
		if err != nil {
			return
		}
		for key, s := range live(ss) {
			if key == "" || s.PID <= 0 {
				t.Errorf("a live session with key %q and pid %d", key, s.PID)
			}
		}
	})
}
