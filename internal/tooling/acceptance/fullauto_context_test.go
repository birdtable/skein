package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// replies are the replies a case writes to an agent's transcript, as Claude does: one every step,
// ending at end, numbered from from; appended where add, else the file is written from its start.
type replies struct {
	path, session string
	end           time.Time
	step          time.Duration
	from          int
	add           bool
}

// repliesOf is replies to the transcript of agent's last start, one a minute ending now, written
// from the file's start.
func repliesOf(t *testing.T, env map[string]string, project, agent, cwd string) replies {
	t.Helper()
	session := launchedSession(t, env, project, agent)
	return replies{path: transcript.Path(env["CLAUDE_CONFIG_DIR"], cwd, session), session: session, end: time.Now().UTC(), step: time.Minute}
}

// write writes r, each reply holding the context the case gives it: the reading a round makes of
// how full the agent's context stands. The case sets the numbers; nothing here is a constant of
// the code.
func (r replies) write(t *testing.T, contexts ...int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, c := range contexts {
		at := r.end.Add(-time.Duration(len(contexts)-1-i) * r.step)
		fmt.Fprintf(&b, `{"sessionId":%q,"type":"assistant","timestamp":%q,"message":{"id":"m%d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n",
			r.session, at.Format(time.RFC3339Nano), r.from+i, c)
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if r.add {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(r.path, flags, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(b.String()); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// climbOf writes the transcript of agent's last start, one reply a minute ending now, each holding
// the context the case gives it.
func climbOf(t *testing.T, env map[string]string, project, agent, cwd string, contexts ...int) {
	t.Helper()
	repliesOf(t, env, project, agent, cwd).write(t, contexts...)
}

// toldTo is how many notes with words in them reached agent: those its inbox holds, and those
// its start took as its first prompt. The kept Engine starts the lead itself, so a note told
// before that start is in the prompt and held no longer.
func toldTo(t *testing.T, env map[string]string, agent, words string) int {
	t.Helper()
	n := strings.Count(enginetest.Inbox(t, env, "tidy", agent), words)
	for call := range strings.SplitSeq(calls(t, env), "\n") {
		if strings.Contains(call, "new-session") && strings.Contains(call, "SKEIN_AGENT="+agent+" ") {
			n += strings.Count(call, words)
		}
	}
	return n
}

// toldTimes waits until agent was told n notes with words in them, failing with what the Engine
// holds after 2 minutes.
func toldTimes(t *testing.T, env map[string]string, run func(...string) string, agent, words string, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for toldTo(t, env, agent, words) < n {
		if time.Now().After(deadline) {
			t.Fatalf("builder-1's context climbed and %s was not told %d times; lead's inbox: %s\nbuilder inbox: %s\nledger: %s\nstatus:\n%s", agent, n, enginetest.Inbox(t, env, "tidy", "lead"), enginetest.Inbox(t, env, "tidy", "builder-1"), enginetest.Ledger(t, env, "tidy"), run("fleet", "show"))
		}
		pauseFor(t, 3*time.Second)
	}
}

// afterRounds waits until the Engine has run n more rounds, counted from the ledger's watch
// lines, calling each between its reads of the ledger.
func afterRounds(t *testing.T, env map[string]string, n int, each func()) {
	t.Helper()
	rounds := strings.Count(enginetest.Ledger(t, env, "tidy"), "watch")
	deadline := time.Now().Add(3 * time.Minute)
	for strings.Count(enginetest.Ledger(t, env, "tidy"), "watch") < rounds+n {
		if time.Now().After(deadline) {
			t.Fatalf("the Engine ran no %d further rounds:\n%s", n, enginetest.Ledger(t, env, "tidy"))
		}
		each()
		pauseFor(t, 3*time.Second)
	}
}

// fullAutoContext is the context part of the full-auto case: an agent whose context climbs past
// its warning's share of the limit the roster gives it is told by the Engine's round, once for the
// climb, so no agent runs into its limit unwarned in the night. One that compacts is its own
// business and its lead is told nothing; one that runs past its limit uncompacted has its lead told
// once what to do. A compaction ends the climb, and the next is told again; a climb longer than a
// read back holds (transcript.MaxTail) is told once too, while the agent goes on writing. No person
// is reached by any of it.
func fullAutoContext(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	posts := ntfyFake(t)
	_, _, agents := leadFleet(t, dir, env, run, "", "every = \"10s\"\n\n[[notify.route]]\nkinds = [\"info\", \"ask\", \"approval\"]\nto = \"operator\"\nchannels = [\"push\"]\n")
	notifyAt(t, env, posts.url)
	status := func(args ...string) string { return run(args...).Out() }
	// the builder kind's limit is 300k tokens, warned at the default share of it
	const limit = 300_000
	if r := run("agent", "start", "builder-1"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	cwd := filepath.Join(agents, "builder-1")
	// 60%, 75%, then 90% of the limit: past the warning
	climbOf(t, env, "tidy", "builder-1", cwd, limit*6/10, limit*75/100, limit*9/10)
	keptByTheEngine(t, dir, env, run)
	// the builder's plugin is firing: its session has a hook event, so the round has no silent hook to tell
	e := event.Event{TS: time.Now(), Project: "tidy", Agent: "builder-1", Session: launchedSession(t, env, "tidy", "builder-1"), Kind: spec.SpoolToolBefore, Src: "hook", V: event.Version}
	e.ID = event.NewID(e.TS)
	if err := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein")).PutEvent(t.Context(), e, nil); err != nil {
		t.Fatal(err)
	}
	const warned = "write the queue state to the run log now, before compaction"
	const stuck = "ask it to write its queue state to the run log and end its turn"
	// told checks the warnings builder-1 got and the notes its lead got
	told := func(when string, agents, lead int) {
		t.Helper()
		if n := toldTo(t, env, "builder-1", warned); n != agents {
			t.Errorf("%s: builder-1 was warned %d times, want %d:\n%s", when, n, agents, enginetest.Inbox(t, env, "tidy", "builder-1"))
		}
		if n, w := toldTo(t, env, "lead", stuck), toldTo(t, env, "lead", warned); n != lead || w != 0 {
			t.Errorf("%s: the lead got %d notes and %d warnings, want %d and none:\n%s", when, n, w, lead, enginetest.Inbox(t, env, "tidy", "lead"))
		}
	}
	// a red says what the rounds did and what they could not read
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		t.Logf("tidy's ledger:\n%s", enginetest.Ledger(t, env, "tidy"))
		for _, name := range []string{"watch.log", "watch.crash.log"} {
			b, err := os.ReadFile(filepath.Join(env[clitest.VarState], "skein", "tidy", name))
			t.Logf("%s (%v):\n%s", name, err, b)
		}
	})
	toldTimes(t, env, status, "builder-1", warned, 1)
	// the climb is one episode: three more rounds tell no one again
	afterRounds(t, env, 3, func() {})
	told("warned", 1, 0)

	// compacted to 20%: the lead is told nothing
	climbOf(t, env, "tidy", "builder-1", cwd, limit*6/10, limit*75/100, limit*9/10, limit*2/10)
	afterRounds(t, env, 2, func() {})
	told("compacted", 1, 0)

	// past the limit and not compacted: a second warning, and one note to the lead
	climbOf(t, env, "tidy", "builder-1", cwd, limit*6/10, limit*75/100, limit*9/10, limit*2/10, limit*11/10)
	toldTimes(t, env, status, "builder-1", warned, 2)
	toldTimes(t, env, status, "lead", stuck, 1)
	afterRounds(t, env, 3, func() {})
	told("past its limit", 2, 1)

	// compacted, then past the warning for more of the file than a read back holds, written
	// after the second climb as Claude writes, replies 200µs apart: a third climb, told once
	// while the agent goes on writing, 5,000 replies between the case's reads, so a crossing
	// read from where a bounded read stops moves by seconds, the warning's key, each round
	over := make([]int, 1+(transcript.MaxTail+transcript.MaxTail/16)/300)
	for i := range over {
		over[i] = limit * 9 / 10
	}
	over[0] = limit * 2 / 10
	const step = 200 * time.Microsecond
	// its crossing two seconds or more after the second climb's: the warning's key is to the second
	pauseFor(t, time.Duration(len(over))*step+2*time.Second)
	long := repliesOf(t, env, "tidy", "builder-1", cwd)
	long.step = step
	long.write(t, over...)
	if st, err := os.Stat(long.path); err != nil || st.Size() <= transcript.MaxTail {
		t.Fatalf("the long climb's transcript is not past MaxTail (%d bytes): %v %v", transcript.MaxTail, st, err)
	}
	toldTimes(t, env, status, "builder-1", warned, 3)
	more := replies{path: long.path, session: long.session, step: step, from: len(over), add: true}
	goesOn := over[1:5001]
	afterRounds(t, env, 3, func() {
		more.end = time.Now().UTC()
		more.write(t, goesOn...)
		more.from += len(goesOn)
	})
	told("after a climb past MaxTail", 3, 1)
	for _, p := range posts.all() {
		if strings.Contains(p, "queue state") {
			t.Errorf("a person was told of builder-1's context: %s", p)
		}
	}
}
