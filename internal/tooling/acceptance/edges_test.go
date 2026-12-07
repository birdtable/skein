package acceptance

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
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
// operator, and stops the agent, each under --apply, is in the machine
// spool as a skein.edge event of the same adapter and op. The fakes log
// their own calls: tmux each argv, claude each argv (FAKE_CLAUDE_LOG), and
// the operator channel, an ntfy server here, each POST. A tmux subcommand
// is matched to the launcher ops that run it (tmuxOps): an anchor's calls
// are as many as its ops' events, and a follower's op has an event. The
// claude fake's agents --json is the session list's, and each POST is a
// notify.send. A dry run writes no edge (R1, cmd/skein's wire_spool.go),
// so every step here applies.
//
// What it costs when this fails: an adapter reaches the outside with no
// record of it, so the one call that broke a run is the one the record
// cannot show.
func TestEveryFakeCallIsAnEdge(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	posts := ntfyFake(t)
	env["FAKE_CLAUDE_LOG"] = filepath.Join(t.TempDir(), "claude.log")
	enginetest.Start(t, dir, env) // after the log, so its worker's claude calls are logged too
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
	// The started agent has no hook event in the spool, which the watch's
	// first round tells the operator (watch.HookSilent).
	// The Engine owns the fleet, so its worker runs the watch's rounds and
	// keeps the notices they send.
	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	if _, err := engine.Own(t.Context(), "tidy", filepath.Join(dir, "skein.toml")); err != nil {
		t.Fatal(err)
	}
	notified := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "events")
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end) && !spoolHas(notified, `"kind":"notified"`); {
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := engine.LetGo(t.Context(), "tidy"); err != nil {
		t.Fatal(err)
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	r := run("stop", "builder", "--apply", "--wait", "20s")
	done()
	if r.Code != 0 || !strings.Contains(r.Out(), "stood down clean") {
		t.Fatalf("stop --apply: exit %d:\n%s", r.Code, r.Out())
	}

	edges := edgeOps(t, filepath.Join(env["XDG_STATE_HOME"], "skein", "_machine", "events"))
	tmux := lines(calls(t, env))
	claude := lines(readFile(env["FAKE_CLAUDE_LOG"]))
	for what, n := range map[string]int{"tmux new-session": countOf(tmux, "new-session"), "tmux kill-session": countOf(tmux, "kill-session"),
		"claude agents --json": len(claude), "ntfy POST": len(posts.all())} {
		if n == 0 {
			t.Fatalf("the fakes logged no %s, so this checked nothing:\ntmux:\n%s\nclaude:\n%s", what, calls(t, env), readFile(env["FAKE_CLAUDE_LOG"]))
		}
	}
	for _, fault := range tmuxFaults(tmux, edges["launcher"]) {
		t.Error(fault)
	}
	// A start's version probe (#4413) calls claude --version, each matched
	// by a runtime claude.detect edge; every other call is a session list.
	var lists, versions []string
	for _, c := range claude {
		switch {
		case strings.HasSuffix(c, " agents --json"):
			lists = append(lists, c)
		case strings.HasSuffix(c, " --version"):
			versions = append(versions, c)
		default:
			t.Errorf("claude %s: no edge op records it", c)
		}
	}
	if n, e := len(lists), count(edges["runtime"], "claude.session_list"); n != e {
		t.Errorf("the claude fake logged %d agents --json, and the spool holds %d runtime claude.session_list edges:\n%s", n, e, strings.Join(claude, "\n"))
	}
	if n, e := len(versions), count(edges["runtime"], "claude.detect"); n != e {
		t.Errorf("the claude fake logged %d --version, and the spool holds %d runtime claude.detect edges:\n%s", n, e, strings.Join(versions, "\n"))
	}
	if n, e := len(posts.all()), count(edges["notify"], "send"); n != e {
		t.Errorf("the ntfy fake took %d POSTs, and the spool holds %d notify send edges: %q", n, e, posts.all())
	}
}

// tmuxFaults are the tmux calls no edge accounts for: a subcommand no op
// runs, an anchor called more or fewer times than its ops' events, or a
// follower whose ops have no event.
func tmuxFaults(calls []string, ops []string) []string {
	by := map[string][]string{}
	for _, c := range calls {
		sub, _, _ := strings.Cut(c, " ")
		by[sub] = append(by[sub], c)
	}
	var faults []string
	for _, sub := range slices.Sorted(func(yield func(string) bool) {
		for s := range by {
			if !yield(s) {
				return
			}
		}
	}) {
		m, known := tmuxOps[sub]
		n := 0
		for _, op := range m.ops {
			n += count(ops, op)
		}
		switch {
		case !known:
			faults = append(faults, fmt.Sprintf("tmux %s: no edge op records it", by[sub][0]))
		case m.anchor && n != len(by[sub]):
			faults = append(faults, fmt.Sprintf("tmux %s: %d calls and %d edges of %v, so %d are in no record:\n%s",
				sub, len(by[sub]), n, m.ops, len(by[sub])-n, strings.Join(by[sub], "\n")))
		case !m.anchor && n == 0:
			faults = append(faults, fmt.Sprintf("tmux %s: %d calls and no edge of %v", sub, len(by[sub]), m.ops))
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

// edgeOps are the machine spool's edge events under dir, each op by its
// adapter.
func edgeOps(t *testing.T, dir string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, p := range files {
		sc := bufio.NewScanner(strings.NewReader(readFile(p)))
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			var e struct {
				Kind string
				Data struct{ Adapter, Op string }
			}
			if json.Unmarshal(sc.Bytes(), &e) != nil || !strings.HasPrefix(e.Kind, "skein.edge.") {
				continue
			}
			out[e.Data.Adapter] = append(out[e.Data.Adapter], e.Data.Op)
		}
	}
	return out
}

// spoolHas is whether a spool file under dir holds s.
func spoolHas(dir, s string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	return slices.ContainsFunc(files, func(p string) bool { return strings.Contains(readFile(p), s) })
}

func readFile(p string) string {
	b, _ := os.ReadFile(p) //nolint:gosec // the test's own files
	return string(b)
}

func lines(s string) []string { return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' }) }

func countOf(calls []string, sub string) int {
	return len(slices.DeleteFunc(slices.Clone(calls), func(c string) bool { return !strings.HasPrefix(c, sub+" ") }))
}

func count(ops []string, op string) int {
	n := 0
	for _, o := range ops {
		if o == op {
			n++
		}
	}
	return n
}
