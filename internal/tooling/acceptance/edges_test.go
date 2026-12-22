package acceptance

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// tmuxOps are, for each tmux subcommand the fake logs, the launcher ops
// whose one call runs it once (anchor) or runs it beside an anchor
// (follower): Start runs new-session and then its three set-options, Close
// has-session and then kill-session, CloseSettled list-sessions (R2's
// check that the session is skein's) and then Close's two, Send send-keys
// twice. A subcommand in neither list is a call no edge op records.
var tmuxOps = map[string]struct {
	anchor bool
	ops    []string
}{
	"new-session":   {true, []string{"tmux.start"}},
	"set-option":    {false, []string{"tmux.start"}},
	"list-sessions": {true, []string{"tmux.list", "tmux.outside", "tmux.list_all", "tmux.close_settled"}},
	"list-panes":    {true, []string{"tmux.state", "tmux.close_dead"}},
	"has-session":   {true, []string{"tmux.close", "tmux.close_settled"}},
	"kill-session":  {false, []string{"tmux.close", "tmux.close_settled", "tmux.close_dead", "tmux.start"}},
	"send-keys":     {false, []string{"tmux.send"}},
}

// Hard rule 10, through the binary: every call a fake adapter makes
// while the binary starts an agent, runs a watch round that tells the
// operator, and stops the agent, each under --apply, is in skein-engine's
// machine events as a skein.edge event of the same adapter and op. The fakes log
// their own calls: tmux each argv, claude each argv (FAKE_CLAUDE_LOG), and
// the operator channel, an ntfy server here, each POST. A tmux subcommand
// is matched to the launcher ops that run it (tmuxOps): an anchor's calls
// are as many as its ops' events, and a follower's op has an event. The
// claude fake's agents --json is the session list's, and each POST is a
// notify.send. A dry run writes no edge (R1, cmd/internal/wire/wire_event.go),
// so every step here applies. The Engine's worker keeps listing while this
// reads and sends its records in batches, so each count of edges is held
// between the fake's calls before the read, once they have arrived, and
// its calls after it.
//
// What it costs when this fails: an adapter reaches the outside with no
// record of it, so the one call that broke a run is the one the record
// cannot show.
func TestEveryFakeCallIsAnEdge(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	posts := ntfyFake(t)
	env["FAKE_CLAUDE_LOG"] = filepath.Join(t.TempDir(), "claude.log")
	env["SKEIN_EDGE_SUM_EVERY"] = "2s" // sums are appended each two seconds, so the wait below sees them
	enginetest.Start(t, dir, env)      // after the log, so its worker's claude calls are logged too
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	notifyAt(t, env, posts.url)
	routeToOperator(t, filepath.Join(dir, "skein.toml"))
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start --apply: exit %d:\n%s", r.Code, r.Out())
	}
	// The started agent has no hook event, which the watch's
	// first round tells the operator (watch.HookSilent).
	// The Engine owns the fleet, so its worker runs the rounds and keeps
	// the notices they send.
	// Where a login service runs the Engine the up stops the one that made
	// the start, and an edge its worker still held would be lost with it (R9).
	enginetest.Settled(t, env)
	keptByTheEngine(t, dir, env, run)
	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	notified := func() bool {
		rows, err := engine.EventsOfKind(t.Context(), "tidy", spec.SpoolNotified, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		return err == nil && len(rows) > 0
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end) && !notified(); {
		time.Sleep(100 * time.Millisecond)
	}
	if r := run("down", "--apply"); r.Code != 0 {
		t.Fatalf("down --apply: exit %d:\n%s", r.Code, r.Out())
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	r := run("stop", "builder", "--apply", "--wait", "20s")
	done()
	if r.Code != 0 || !strings.Contains(r.Out(), "stood down clean") {
		t.Fatalf("stop --apply: exit %d:\n%s", r.Code, r.Out())
	}

	logged := func() fakeCalls {
		return fakeCalls{tmux: lines(calls(t, env)), claude: lines(readFile(env["FAKE_CLAUDE_LOG"])), posts: len(posts.all())}
	}
	first := logged()
	for what, n := range map[string]int{"tmux new-session": countOf(first.tmux, "new-session"), "tmux kill-session": countOf(first.tmux, "kill-session"),
		"claude agents --json": len(first.claude), "ntfy POST": first.posts} {
		if n == 0 {
			t.Fatalf("the fakes logged no %s, so this checked nothing:\ntmux:\n%s\nclaude:\n%s", what, calls(t, env), readFile(env["FAKE_CLAUDE_LOG"]))
		}
	}
	var faults []string
	for end := time.Now().Add(40 * time.Second); ; {
		before := logged()
		// A batch is sent at most 10 seconds after its first record.
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(11 * time.Second):
		}
		sums, err := engine.MachineEventSums(t.Context(), spec.EdgeKindPrefix, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		faults = edgeFaults(before, logged(), sums)
		if len(faults) == 0 || time.Now().After(end) {
			break
		}
	}
	for _, f := range faults {
		t.Error(f)
	}
}

// fakeCalls is what the fakes have logged: tmux's and claude's lines, and
// how many POSTs the operator channel took.
type fakeCalls struct {
	tmux, claude []string
	posts        int
}

// edgeCounts are the sums as counts by adapter and op: all, the edges of a call that
// ran (ok or failed), and bounded, those the fake must have seen: every one but a
// failed edge whose reason says the call ran past its deadline or was cancelled, which
// the machine can kill before the fake logs it. A refused edge, held back before it ran,
// is in neither. The calls before the read are at most all, and the calls after it at
// least bounded.
func edgeCounts(sums []spec.EventSum) (all, bounded map[string]int) {
	all, bounded = map[string]int{}, map[string]int{}
	for _, s := range sums {
		k := s.Adapter + " " + s.Op
		if s.Outcome == spec.OutcomeRefused {
			continue
		}
		all[k] += s.Count
		// the reasons edges.ReasonTimeout and edges.ReasonCanceled, which a test package does not import
		if s.Outcome == spec.OutcomeOK || (s.Reason != "timeout" && s.Reason != "canceled") {
			bounded[k] += s.Count
		}
	}
	return all, bounded
}

// outcomesOf is each edge of one adapter and op with its outcome and count, for a failure's text.
func outcomesOf(sums []spec.EventSum, edge string) string {
	var out []string
	for _, s := range sums {
		if s.Adapter+" "+s.Op == edge {
			out = append(out, fmt.Sprintf("%s x%d %s", s.Outcome, s.Count, s.Reason))
		}
	}
	return strings.Join(out, "; ")
}

// edgeFaults are the fakes' calls the sums do not account for: each count of
// edges that ran is at least the calls before the read, and the edges that did not time out
// or cancel at most those after it.
func edgeFaults(before, after fakeCalls, sums []spec.EventSum) []string {
	edges, answered := edgeCounts(sums)
	faults := tmuxFaults(before.tmux, after.tmux, edges, answered)
	// A start's version probe calls claude --version, each matched
	// by a runtime claude.detect edge; every other call is a session list.
	ending := func(calls []string, suffix string) int {
		n := 0
		for _, c := range calls {
			if strings.HasSuffix(c, suffix) {
				n++
			}
		}
		return n
	}
	for _, c := range after.claude {
		if !strings.HasSuffix(c, " agents --json") && !strings.HasSuffix(c, " --version") {
			faults = append(faults, fmt.Sprintf("claude %s: no edge op records it", c))
		}
	}
	for _, c := range []struct {
		what      string
		low, high int
		edge      string
	}{
		{"agents --json calls of the claude fake", ending(before.claude, " agents --json"), ending(after.claude, " agents --json"), "runtime claude.session_list"},
		{"--version calls of the claude fake", ending(before.claude, " --version"), ending(after.claude, " --version"), "runtime claude.detect"},
		{"POSTs to the ntfy fake", before.posts, after.posts, "notify send"},
	} {
		if e, a := edges[c.edge], answered[c.edge]; e < c.low || a > c.high {
			faults = append(faults, fmt.Sprintf("%d to %d %s, and the Engine holds %d %s edges that ran, %d of them not a timeout or a cancel (%s)", c.low, c.high, c.what, e, c.edge, a, outcomesOf(sums, c.edge)))
		}
	}
	return faults
}

// tmuxFaults are the tmux calls no edge accounts for: a subcommand no op
// runs, an anchor with fewer edges than its calls before the read or more
// than its calls after it, or a follower whose ops have no event. Edges that ran
// bound the calls before the read, those that did not time out or cancel the calls after it.
func tmuxFaults(before, after []string, edges, answered map[string]int) []string {
	by := func(calls []string) map[string][]string {
		out := map[string][]string{}
		for _, c := range calls {
			sub, _, _ := strings.Cut(c, " ")
			out[sub] = append(out[sub], c)
		}
		return out
	}
	first, last := by(before), by(after)
	var faults []string
	for _, sub := range slices.Sorted(maps.Keys(last)) {
		m, known := tmuxOps[sub]
		n, nOK := 0, 0
		for _, op := range m.ops {
			n += edges["launcher "+op]
			nOK += answered["launcher "+op]
		}
		switch {
		case !known:
			faults = append(faults, fmt.Sprintf("tmux %s: no edge op records it", last[sub][0]))
		case m.anchor && (n < len(first[sub]) || nOK > len(last[sub])):
			faults = append(faults, fmt.Sprintf("tmux %s: %d to %d calls and %d edges of %v:\n%s",
				sub, len(first[sub]), len(last[sub]), n, m.ops, strings.Join(last[sub], "\n")))
		case !m.anchor && n == 0 && len(first[sub]) > 0:
			faults = append(faults, fmt.Sprintf("tmux %s: %d calls and no edge of %v", sub, len(first[sub]), m.ops))
		}
	}
	return faults
}

// routeToOperator has the roster at path send every kind of notice to the
// operator's push channel.
func routeToOperator(t *testing.T, path string) {
	t.Helper()
	route := "\n[[notify.route]]\nkinds = [\"info\", \"ask\", \"approval\"]\nto = \"operator\"\nchannels = [\"push\"]\n"
	if err := os.WriteFile(path, []byte(readFile(path)+route), 0o600); err != nil {
		t.Fatal(err)
	}
}

// ntfyPosts is the fake ntfy server's url and every POST it took.
type ntfyPosts struct {
	url string
	mu  sync.Mutex
	got []string
}

func (p *ntfyPosts) all() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

// ntfyFake is an ntfy topic on a server of the test's own, which logs each
// POST and answers as ntfy does.
func ntfyFake(t *testing.T) *ntfyPosts {
	t.Helper()
	p := &ntfyPosts{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.got = append(p.got, r.Method+" "+r.URL.Path+" "+string(b))
		p.mu.Unlock()
		_, _ = io.WriteString(w, `{"id":"fake"}`)
	}))
	t.Cleanup(srv.Close)
	p.url = srv.URL + "/skein"
	return p
}

// notifyAt points machine.toml's operator channel at url.
func notifyAt(t *testing.T, env map[string]string, url string) {
	t.Helper()
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	if err := os.MkdirAll(filepath.Dir(mt), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(mt, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own config
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(f, "\n[notify]\nntfy = %q\n", url); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func readFile(p string) string {
	b, _ := os.ReadFile(p) //nolint:gosec // the test's own files
	return string(b)
}

func lines(s string) []string { return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' }) }

func countOf(calls []string, sub string) int {
	return len(slices.DeleteFunc(slices.Clone(calls), func(c string) bool { return !strings.HasPrefix(c, sub+" ") }))
}
