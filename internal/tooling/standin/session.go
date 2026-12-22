package standin

import (
	"github.com/birdtable/go-proc/proc"

	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A session is what tmux and Superset host for an agent: a folder of the
// stand-in's, and, where its command line carries a session id, the Claude
// session it plays, which started and went idle. That session is an entry
// in fake-agents.json in its config home, which the claude stand-in prints
// for agents --json, with the pid of a process of its own: a hold that runs
// while the session's folder is there, in a session of its own as the real
// host's server runs, so a run of skein that ends, and the process group it
// leaves, take no session with them.

// begin starts the process of the session in folder dir, a hold of this
// stand-in's, detached through go-proc as a host's server runs, and writes
// its pid and its tree's id there.
func begin(s sys, dir string) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	t, err := proc.Start(proc.Detached{Path: self, Args: []string{holdArg, dir}, Env: s.environ})
	if err != nil {
		return 0, err
	}
	pid := t.Leader.Pid()
	if err := os.WriteFile(filepath.Join(dir, "tree"), []byte(string(t.ID)+"\n"), 0o600); err != nil {
		return 0, err
	}
	return pid, os.WriteFile(filepath.Join(dir, "pid"), []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

// ended ends the session process tree id names, whose leader is pid, and
// waits until the process table no longer holds that process, as a closed
// claude is gone at a park's first look (X-162). The hold also ends by itself
// once its folder is gone, and a process that has exited is read until it is
// reaped, so EndTreeID's answer is not enough on a loaded machine. go-proc
// signals the tree only while its leader is the process begin started: a
// leader already gone is ErrStale, and nothing is signalled.
func ended(id string, pid int) {
	if id == "" {
		return
	}
	born, err := proc.StartOf(pid)
	_, _ = proc.EndTreeID(proc.TreeID(id), 0) //nolint:errcheck // a tree already gone is the end asked for
	// Thirty seconds at most, so a process nothing reaps cannot hang a close.
	for i := 0; err == nil && i < 3000; i++ {
		now, gone := proc.StartOf(pid)
		if gone != nil || !now.Equal(born) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pidIn is the pid of the session in dir, 0 when there is none.
func pidIn(dir string) int {
	n, err := strconv.Atoi(firstLine(filepath.Join(dir, "pid")))
	if err != nil {
		return 0
	}
	return n
}

// entry is the session's line in agents --json, as the shell fakes wrote it.
func entry(sid string, pid int, cwd, name string) string {
	return `{"sessionId": ` + jsonString(sid) + `, "pid": ` + strconv.Itoa(pid) + `, "cwd": ` + jsonString(cwd) + `, "name": ` + jsonString(name) + `, "kind": "interactive", "status": "idle", "startedAt": 1792500000000}`
}

// A played is a Claude session a host's session plays: its config home, its
// session id, its folder and its name.
type played struct{ home, sid, cwd, name string }

// play makes the session in dir play p: its process, its entry, and p's
// home's fake-agents.json written again from every session in all.
func play(s sys, dir string, p played, all func() []string) error {
	home := p.home
	if err := os.WriteFile(filepath.Join(dir, "home"), []byte(home+"\n"), 0o600); err != nil {
		return err
	}
	pid, err := begin(s, dir)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "entry.json"), []byte(entry(p.sid, pid, p.cwd, p.name)), 0o600); err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o750); err != nil {
		return err
	}
	return regen(home, all())
}

// unplay disposes of the session in dir: its folder, its entry in its
// home's list, and its process.
func unplay(dir string, all func() []string) error {
	home, tree := firstLine(filepath.Join(dir, "home")), firstLine(filepath.Join(dir, "tree"))
	pid := pidIn(dir)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if home != "" {
		if err := regen(home, all()); err != nil {
			return err
		}
	}
	ended(tree, pid)
	return nil
}

// regen writes home's fake-agents.json from the entry of every session in
// dirs whose home it is.
func regen(home string, dirs []string) error {
	var es []string
	for _, d := range dirs {
		e, err := os.ReadFile(filepath.Join(d, "entry.json")) //nolint:gosec // G304: a session this stand-in wrote
		if err != nil || firstLine(filepath.Join(d, "home")) != home {
			continue
		}
		es = append(es, strings.SplitN(string(e), "\n", 2)[0])
	}
	out := filepath.Join(home, "fake-agents.json")
	if err := os.WriteFile(out+".tmp", []byte("["+strings.Join(es, ",")+"]\n"), 0o600); err != nil { //nolint:gosec // G703: the config home the test names, as claude's own
		return err
	}
	return os.Rename(out+".tmp", out)
}

// firstLine is the first line of the file at path, "" when there is none.
func firstLine(path string) string {
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file of the stand-in's own folders
	if err != nil {
		return ""
	}
	return strings.SplitN(string(b), "\n", 2)[0]
}

// folders is every folder in dir, by name, as a shell's glob lists them.
func folders(dir string) []string {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	slices.Sort(out)
	return out
}

// exists is whether there is a file or folder at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// jsonString is s as a JSON string: a folder's path goes into an entry as
// one, and a \ in a path is an escape in JSON.
func jsonString(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(s); err != nil {
		return `""`
	}
	return strings.TrimSuffix(b.String(), "\n")
}
