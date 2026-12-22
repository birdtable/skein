package standin_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// steps runs a stand-in's calls in turn against one environment.
type steps struct {
	t    *testing.T
	impl string
	argv []string
	env  []string
}

// want runs args and holds what it printed and its code to want.
func (s steps) want(want result, args ...string) {
	s.t.Helper()
	s.wantWith(nil, want, args...)
}

func (s steps) wantWith(env []string, want result, args ...string) {
	s.t.Helper()
	if got := run(s.t, s.argv, append(append([]string{}, s.env...), env...), args...); got != want {
		s.t.Errorf("%s: %v: %+v, want %+v", s.impl, args, got, want)
	}
}

var pidIn = regexp.MustCompile(`"pid": (\d+)`)

// agents is home's fake-agents.json with each pid as P, and the pids.
func agents(t *testing.T, home string) (string, []int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "fake-agents.json"))
	if err != nil {
		return "", nil
	}
	var pids []int
	for _, m := range pidIn.FindAllStringSubmatch(string(b), -1) {
		n, _ := strconv.Atoi(m[1])
		pids = append(pids, n)
	}
	return pidIn.ReplaceAllString(string(b), `"pid": P`), pids
}

// session is an agents --json entry as the hosts write it, its pid P.
func session(sid, cwd, name string) string {
	path, err := json.Marshal(cwd)
	if err != nil {
		return err.Error()
	}
	return `{"sessionId": "` + sid + `", "pid": P, "cwd": ` + string(path) + `, "name": "` + name + `", "kind": "interactive", "status": "idle", "startedAt": 1792500000000}`
}

// holds checks that each of pids runs, or with not that none does.
func holds(t *testing.T, impl string, pids []int, running bool) {
	t.Helper()
	for _, p := range pids {
		if alive, known := processAlive(p); known && alive != running {
			t.Errorf("%s: session process %d running %v, want %v", impl, p, alive, running)
		}
	}
}

// processAlive is whether pid is a process the table still has, read from
// the table alone, and whether that could be read.
func processAlive(pid int) (alive, known bool) {
	_, err := proc.StartOf(pid)
	return err == nil, err == nil || errors.Is(err, proc.ErrNoProcess)
}

func file(t *testing.T, path string) string {
	t.Helper()
	b, _ := os.ReadFile(path)
	return string(b)
}

// The gh stand-in prints the issue or repo the test names, and nothing
// reaches a network.
//
// What it costs when this fails: the forge's tests read a ticket's state
// from a stand-in that answers what gh never does.
func TestTheGhStandInAnswersAsTheScriptDid(t *testing.T) {
	t.Parallel()
	state := filepath.Join(t.TempDir(), "issue.json")
	if err := os.WriteFile(state, []byte(`{"state":"OPEN"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for impl, argv := range programs(t, "gh") {
		s := steps{t, impl, argv, []string{"SKEIN_FAKE_GH_STATE="}}
		s.want(result{"", "fake gh: only api is faked, got: repo list\n", 2}, "repo", "list")
		s.want(result{"", "gh: HTTP 404: Not Found\n", 1}, "api", "repos/acme/acme/issues/1")
		s.wantWith([]string{"SKEIN_FAKE_GH_STATE=" + state}, result{`{"state":"OPEN"}`, "", 0}, "api", "repos/acme/acme/issues/1")
	}
}

// The tmux stand-in hosts sessions as folders, keeps their labels, plays a
// Claude session for a command line with a session id, and ends it at
// kill-session, returning once its process is gone.
//
// What it costs when this fails: the tmux launcher's tests, and every
// acceptance test that starts an agent, pass against a host that answers
// what tmux never does, or a park waits on a session a kill left running.
func TestTheTmuxStandInAnswersAsTheScriptDid(t *testing.T) {
	t.Parallel()
	for impl, argv := range programs(t, "tmux") {
		d, home := t.TempDir(), filepath.Join(t.TempDir(), "claude")
		s := steps{t, impl, argv, []string{"SKEIN_FAKE_TMUX_DIR=" + d, "CLAUDE_CONFIG_DIR=", "SKEIN_FAKE_TMUX_FAIL=", "SKEIN_FAKE_TMUX_PROBE="}}
		s.want(result{"", "no server running on /tmp/fake\n", 1}, "list-sessions")
		s.want(result{}, "new-session", "-d", "-s", "acme-hub", "-c", "/w/acme", "-e", "CLAUDE_CONFIG_DIR="+home, "-e", "X=1", "--", "claude", "--session-id", "1234-ab")
		sd := filepath.Join(d, "sessions", "acme-hub")
		if got := file(t, filepath.Join(sd, "env")) + file(t, filepath.Join(sd, "dir")) + file(t, filepath.Join(sd, "argv")); got != "CLAUDE_CONFIG_DIR="+home+"\nX=1\n/w/acme\nclaude\n--session-id\n1234-ab\n" {
			t.Errorf("%s: the session's files: %q", impl, got)
		}
		list, pids := agents(t, home)
		if list != "["+session("1234-ab", "/w/acme", "acme-hub")+"]\n" || len(pids) != 1 {
			t.Errorf("%s: agents after new-session: %q", impl, list)
		}
		holds(t, impl, pids, true)
		s.want(result{"", "duplicate session: acme-hub\n", 1}, "new-session", "-d", "-s", "acme-hub", "--", "sh")
		s.want(result{"", "fake tmux: new-session: unknown sh\n", 64}, "new-session", "-d", "-s", "other", "sh")
		s.want(result{}, "set-option", "-t", "=acme-hub:", "@skein-project", "acme")
		s.want(result{"", "no such session: =acme-hub\n", 1}, "set-option", "-t", "=acme-hub", "@skein-agent", "hub")
		s.want(result{}, "set-option", "-t", "=acme-hub:", "@skein-agent", "hub")
		s.want(result{"acme-hub\tacme\thub\n", "", 0}, "list-sessions")
		s.want(result{}, "has-session", "-t", "=acme-hub")
		s.want(result{"0 \n", "", 0}, "list-panes", "-t", "=acme-hub:", "-F", "#{pane_dead} #{pane_dead_status}")
		s.want(result{}, "new-session", "-d", "-s", "skein-probe-1")
		s.want(result{"0 \n", "", 0}, "list-panes", "-t", "=skein-probe-1:")
		s.want(result{}, "respawn-pane", "-k", "-t", "=skein-probe-1:", "exit 7")
		s.want(result{"1 7\n", "", 0}, "list-panes", "-t", "=skein-probe-1:")
		s.want(result{}, "new-session", "-d", "-s", "skein-probe-2")
		s.wantWith([]string{"SKEIN_FAKE_TMUX_PROBE=0"}, result{}, "respawn-pane", "-k", "-t", "=skein-probe-2:", "exit 7")
		s.want(result{"1 0\n", "", 0}, "list-panes", "-t", "=skein-probe-2:")
		s.wantWith([]string{"SKEIN_FAKE_TMUX_FAIL=acme"}, result{"", "fake tmux: told to fail\n", 1}, "has-session", "-t", "=acme-hub")
		s.want(result{"tmux fake\n", "", 0}, "-V")
		s.want(result{"", "", 0}, "send-keys", "-t", "=acme-hub:", "-l", "x")
		s.want(result{}, "kill-session", "-t", "=acme-hub")
		if list, _ := agents(t, home); list != "[]\n" || dirExists(sd) {
			t.Errorf("%s: after kill-session: agents %q, folder there %v", impl, list, dirExists(sd))
		}
		holds(t, impl, pids, false)
		s.want(result{"", "can't find session\n", 1}, "kill-session", "-t", "=acme-hub")
		s.want(result{"", "can't find session\n", 1}, "has-session", "-t", "=acme-hub")
		calls, probes := lines(file(t, filepath.Join(d, "calls.log"))), lines(file(t, filepath.Join(d, "probe.log")))
		if len(calls) != 16 || len(probes) != 7 || probes[0] != "new-session -d -s skein-probe-1" {
			t.Errorf("%s: %d calls and probes %q", impl, len(calls), probes)
		}
	}
}

// The superset stand-in hosts workspaces, terminals and the desktop's panes
// as folders, in Superset 1.40.0's shapes, plays a Claude session for a
// terminal whose command line has a session id, and ends it when its
// terminal, its pane or its workspace goes.
//
// What it costs when this fails: the Superset launcher's tests pass against
// a host that answers what Superset never does, or leave a session running
// that a close should have ended.
func TestTheSupersetStandInAnswersAsTheScriptDid(t *testing.T) {
	t.Parallel()
	const ws1, ws2 = "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"
	const t1, t2, t3 = "10000000-0000-4000-8000-000000000001", "10000000-0000-4000-8000-000000000002", "10000000-0000-4000-8000-000000000003"
	for impl, argv := range programs(t, "superset") {
		d, home := t.TempDir(), filepath.Join(t.TempDir(), "claude")
		s := steps{t, impl, argv, []string{"SKEIN_FAKE_SUPERSET_DIR=" + d, "CLAUDE_CONFIG_DIR=", "SKEIN_FAKE_SUPERSET_FAIL=", "SKEIN_FAKE_SUPERSET_EMPTY=", "SKEIN_FAKE_SUPERSET_NOPANE="}}
		s.want(result{`[{"name":"acme","id":"a0000000-0000-4000-8000-000000000001","path":"/w/acme"},{"name":"tidy","id":"a0000000-0000-4000-8000-000000000002","path":"/w/tidy"}]` + "\n", "", 0}, "projects", "list", "--json")
		s.want(result{"", "Error: --tag requires --project\n", 1}, "workspaces", "create", "--name", "x", "--tag", "skein-acme")
		w1 := `{"id":"` + ws1 + `","projectId":"acme","name":"acme-hub","type":"worktree","tags":"skein-acme","archivedAt":null}`
		s.want(result{`{"workspace":` + w1 + `,"terminals":[],"agents":[],"alreadyExists":false}` + "\n", "", 0}, "workspaces", "create", "--local", "--json", "--project", "acme", "--name", "acme-hub", "--tag", "skein-acme")
		w2 := `{"id":"` + ws2 + `","projectId":null,"name":"s1","type":"session","tags":"","worktreePath":"~/.superset/sessions/s1","branch":"main","archivedAt":null}`
		s.want(result{`{"workspace":` + w2 + `,"terminals":[],"agents":[],"alreadyExists":false}` + "\n", "", 0}, "workspaces", "create", "--session", "--name", "s1")
		s.want(result{"[" + w1 + "," + w2 + "]\n", "", 0}, "workspaces", "list", "--json")
		s.want(result{"[" + w1 + "]\n", "", 0}, "workspaces", "list", "--tag", "skein-acme")
		s.want(result{strings.Replace(w2, `"tags":""`, `"tags":["skein-s1"]`, 1) + "\n", "", 0}, "workspaces", "update", ws2, "--tag", "skein-s1")
		s.want(result{"", "Error: Workspace not found on host fake: nope\n", 1}, "workspaces", "update", "nope", "--tag", "x")
		s.wantWith([]string{"SKEIN_FAKE_SUPERSET_EMPTY=1"}, result{"[]\n", "", 0}, "workspaces", "list")

		line := func(flag, sid string) string { return "env CLAUDE_CONFIG_DIR=" + home + " claude " + flag + " " + sid }
		s.want(result{`{"terminalId":"` + t1 + `","status":"active"}` + "\n", "", 0}, "terminals", "create", "--workspace", ws1, "--cwd", "/w/acme", "--command", line("--session-id", "abcd-12"))
		list, pids := agents(t, home)
		if list != "["+session("abcd-12", "/w/acme", "acme-hub")+"]\n" || len(pids) != 1 {
			t.Errorf("%s: agents after terminals create: %q", impl, list)
		}
		holds(t, impl, pids, true)
		s.want(result{`{"activeTabId":null,"tabs":[{"id":"tab-pane-1","panes":[{"id":"pane-1","kind":"terminal","terminalId":"` + t1 + `"}]}]}` + "\n", "", 0}, "panes", "list", "--workspace", ws1)
		s.want(result{`{"sessions":[{"terminalId":"` + t1 + `","workspaceId":"` + ws1 + `","exited":false,"exitCode":0}]}` + "\n", "", 0}, "terminals", "list", "--workspace", ws1)
		s.want(result{`{"workspaces":[{"id":"` + ws1 + `","name":"acme-hub","terminals":[{"id":"` + t1 + `","agent":null}]},{"id":"` + ws2 + `","name":"s1","terminals":[]}]}` + "\n", "", 0}, "snapshot")
		s.want(result{}, "terminals", "send", "--workspace", ws1, "--terminal", t1, "--text", "hi")
		s.want(result{"", "Error: Workspace not found on host fake: " + ws2 + "\n", 1}, "terminals", "send", "--workspace", ws2, "--terminal", t1, "--text", "hi")
		s.want(result{`{"terminalId":"` + t1 + `","status":"disposed"}` + "\n", "", 0}, "terminals", "close", "--workspace", ws1, "--terminal", t1)
		if list, _ := agents(t, home); list != "[]\n" {
			t.Errorf("%s: agents after terminals close: %q", impl, list)
		}
		holds(t, impl, pids, false)

		s.want(result{`{"terminalId":"` + t2 + `","status":"active"}` + "\n", "", 0}, "terminals", "create", "--workspace", ws1, "--cwd", "/w/acme", "--command", line("--resume", "ef-01"))
		_, pids = agents(t, home)
		holds(t, impl, pids, true)
		s.want(result{`{"paneId":"pane-2","closed":true}` + "\n", "", 0}, "panes", "close", "--workspace", ws1, "--pane", "pane-2")
		if list, _ := agents(t, home); list != "[]\n" || dirExists(filepath.Join(d, "ws", ws1, "terms", t2)) {
			t.Errorf("%s: after panes close: agents %q", impl, list)
		}
		holds(t, impl, pids, false)
		s.want(result{"", "Error: Pane not found: pane-9\n", 1}, "panes", "close", "--workspace", ws1, "--pane", "pane-9")
		s.want(result{"", "fake superset refuses a new-tab with no --terminal\n", 64}, "panes", "new-tab", "--workspace", ws1)
		s.want(result{`{"paneId":"pane-3"}` + "\n", "", 0}, "panes", "new-tab", "--workspace", ws1, "--terminal", t1)

		s.wantWith([]string{"SKEIN_FAKE_SUPERSET_NOPANE=1"}, result{`{"terminalId":"` + t3 + `","status":"active"}` + "\n", "", 0}, "terminals", "create", "--workspace", ws1, "--cwd", "/w/acme", "--command", line("--session-id", "77-aa"))
		s.want(result{`{"activeTabId":null,"tabs":[{"id":"tab-pane-1","panes":[{"id":"pane-1","kind":"terminal","terminalId":"` + t1 + `"}]},{"id":"tab-pane-3","panes":[{"id":"pane-3","kind":"terminal","terminalId":"` + t1 + `"}]}]}` + "\n", "", 0}, "panes", "list", "--workspace", ws1)
		_, pids = agents(t, home)
		holds(t, impl, pids, true)
		s.want(result{`{"deleted":["` + ws1 + `"],"warnings":[]}` + "\n", "", 0}, "workspaces", "archive", ws1)
		if list, _ := agents(t, home); list != "[]\n" {
			t.Errorf("%s: agents after archive: %q", impl, list)
		}
		holds(t, impl, pids, false)
		s.want(result{`{"deleted":["` + ws1 + `"],"warnings":[]}` + "\n", "", 0}, "workspaces", "archive", ws1)
		s.want(result{"", "Error: Workspace not found on host fake: " + ws1 + "\n", 1}, "workspaces", "open", ws1)
		s.want(result{`{"id":"` + ws2 + `","url":"superset://v2-workspace/` + ws2 + `"}` + "\n", "", 0}, "workspaces", "open", ws2)
		s.wantWith([]string{"SKEIN_FAKE_SUPERSET_FAIL=open"}, result{"", "fake superset: told to fail\n", 1}, "workspaces", "open", ws2)
		s.want(result{"", "fake superset: unknown --bad\n", 64}, "workspaces", "list", "--bad")
		s.want(result{"", "fake superset refuses: hosts list\n", 64}, "hosts", "list")
		if n := len(lines(file(t, filepath.Join(d, "calls.log")))); n != 30 {
			t.Errorf("%s: %d calls logged", impl, n)
		}
	}
}

func dirExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

// TestTheSupersetStandInListsAnyPathAndNameAsJSON holds what the stand-in
// prints to JSON whatever a workspace's folder and name hold: a backslash,
// as in every path Windows writes, and a quote come back as they were put.
//
// What it costs when this fails: on Windows the launcher's tests read
// "invalid escape sequence" where a workspace's folder should be, and test
// the launcher's handling of a broken list, not of a workspace.
func TestTheSupersetStandInListsAnyPathAndNameAsJSON(t *testing.T) {
	t.Parallel()
	const ws = "00000000-0000-4000-8000-000000000001"
	const folder, name, tag = `C:\Users\someone\acme "one"`, `acme\"hub"`, `skein-"acme"\n`
	ran := 0
	for impl, argv := range programs(t, "superset") {
		ran++
		d := isolate.TempDir(t)
		env := []string{"SKEIN_FAKE_SUPERSET_DIR=" + d, "CLAUDE_CONFIG_DIR=", "SKEIN_FAKE_SUPERSET_FAIL=", "SKEIN_FAKE_SUPERSET_EMPTY=", "SKEIN_FAKE_SUPERSET_NOPANE="}
		if got := run(t, argv, env, "workspaces", "create", "--local", "--json", "--project", "acme", "--name", name, "--tag", tag); got.code != 0 {
			t.Fatalf("%s: create: %+v", impl, got)
		}
		write(t, filepath.Join(d, "ws", ws, "path"), folder+"\n")
		got := run(t, argv, env, "workspaces", "list", "--json")
		var listed []struct {
			Name, Tags, WorktreePath string
		}
		if err := json.Unmarshal([]byte(got.out), &listed); err != nil {
			t.Fatalf("%s: the list is not JSON: %v\n%s", impl, err, got.out)
		}
		if len(listed) != 1 || listed[0].Name != name || listed[0].Tags != tag || listed[0].WorktreePath != folder {
			t.Errorf("%s: listed %+v, want the name %q, the tag %q and the folder %q", impl, listed, name, tag, folder)
		}
		got = run(t, argv, env, "snapshot")
		var snap struct{ Workspaces []struct{ Name string } }
		if err := json.Unmarshal([]byte(got.out), &snap); err != nil || len(snap.Workspaces) != 1 || snap.Workspaces[0].Name != name {
			t.Errorf("%s: the snapshot names %+v (%v), want %q\n%s", impl, snap, err, name, got.out)
		}
	}
	if ran == 0 {
		t.Fatal("no superset stand-in ran: the test read nothing")
	}
}
