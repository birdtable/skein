package standin

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The claude stand-in's background sessions, as claude --bg hosts them: each
// is a folder under <home>/fake-bg, named for its short id, holding what it
// was started with and, while it runs, the pid of a process of its own
// (session.go's hold). stop ends the process and keeps the folder, as claude
// keeps a stopped session's conversation; agents --json lists the running
// ones, and the stopped ones too with --all.
//
//	<home>/fake-bg/<id>/session.json  the session, as agents --json lists it
//	<home>/fake-bg/<id>/environ       the environment of the start that made it
//	<home>/fake-bg/<id>/stopped       there once stop ended it
//	FAKE_CLAUDE_BG_ID                 the short id the next start takes: a test's
//	                                  way to plant a session skein did not start
//	fake-mode mute                    a start prints no backgrounded line
//	fake-mode untrusted               a start is refused, as in an untrusted folder

// bgHome is where home's background sessions are.
func bgHome(home string) string { return filepath.Join(home, "fake-bg") }

// A bgSession is a background session, in the keys agents --json prints.
// PID and Status are a running session's alone.
type bgSession struct {
	PID       int    `json:"pid,omitempty"`
	ID        string `json:"id"`
	Cwd       string `json:"cwd"`
	Kind      string `json:"kind"`
	StartedAt int64  `json:"startedAt"`
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Status    string `json:"status,omitempty"`
	State     string `json:"state"`
}

// bgRead is the session in dir as agents --json lists it now, and whether
// it runs.
func bgRead(dir string) (bgSession, bool, error) {
	var b bgSession
	raw, err := os.ReadFile(filepath.Join(dir, "session.json")) //nolint:gosec // G304: a session this stand-in wrote
	if err != nil {
		return b, false, err
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return b, false, err
	}
	runs := !exists(filepath.Join(dir, "stopped"))
	b.PID, b.Status = 0, ""
	if runs {
		b.PID, b.Status = pidIn(dir), "idle"
	}
	return b, runs, nil
}

// bgListed is home's background sessions as agents --json prints them: the
// running ones, the stopped ones too when all, and only those in cwd when
// one is named.
func bgListed(home string, all bool, cwd string) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for _, dir := range folders(bgHome(home)) {
		b, runs, err := bgRead(dir)
		if err != nil {
			return nil, err
		}
		if (!runs && !all) || (cwd != "" && filepath.Clean(cwd) != filepath.Clean(b.Cwd)) {
			continue
		}
		raw, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

// bgMerged is fixture, the list a test wrote, with home's background
// sessions after it.
func bgMerged(fixture []byte, bg []json.RawMessage) ([]byte, error) {
	var list []json.RawMessage
	if err := json.Unmarshal(fixture, &list); err != nil {
		return nil, fmt.Errorf("fake-agents.json, which the background sessions are listed after: %w", err)
	}
	out, err := json.Marshal(append(list, bg...))
	return append(out, '\n'), err
}

// bgFlags is what a background start's flags say: the name, the session it
// resumes, and whether it was handed the session id --bg ignores.
type bgFlags struct {
	name, resume string
	sessionID    bool
}

func parseBg(args []string) bgFlags {
	var f bgFlags
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		next := ""
		if i+1 < len(args) {
			next = args[i+1]
		}
		switch a := args[i]; {
		case strings.HasPrefix(a, "--name="):
			f.name = strings.TrimPrefix(a, "--name=")
		case a == "--name":
			f.name = next
		case a == "--resume":
			f.resume = next
		case a == "--session-id":
			f.sessionID = true
		}
	}
	return f
}

// bgStart is claude --bg: it starts a session in the folder it is run in,
// with its environment, and prints the line that names it.
func bgStart(s sys, home, mode string, args []string) (int, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return failed(s, err)
	}
	if mode == "untrusted" {
		return say(s.errOut, 1, "Workspace not trusted. Run `claude` in %s once and accept the trust prompt, then retry.", cwd)
	}
	f := parseBg(args)
	if f.sessionID {
		_, _ = say(s.errOut, 0, "warning: --bg manages the session id; ignoring --session-id (use --resume <id> to continue an existing session)")
	}
	up := exists(bgHome(home))
	b, err := bgSessionFor(s, home, f)
	if err != nil {
		return failed(s, err)
	}
	b.Cwd, b.StartedAt, b.PID, b.Status = cwd, time.Now().UnixMilli(), 0, ""
	if f.name != "" {
		b.Name = f.name
	}
	dir := filepath.Join(bgHome(home), b.ID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return failed(s, err)
	}
	if tree := firstLine(filepath.Join(dir, "tree")); tree != "" && !exists(filepath.Join(dir, "stopped")) {
		ended(tree, pidIn(dir)) // a start over a running session takes its place
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return failed(s, err)
	}
	for name, data := range map[string][]byte{"session.json": raw, "environ": []byte(strings.Join(s.environ, "\n") + "\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return failed(s, err)
		}
	}
	if _, err := begin(s, dir); err != nil {
		return failed(s, err)
	}
	if err := os.Remove(filepath.Join(dir, "stopped")); err != nil && !os.IsNotExist(err) {
		return failed(s, err)
	}
	if !up {
		_, _ = say(s.out, 0, "Starting background service…")
	}
	if mode == "mute" {
		return 0, true
	}
	return say(s.out, 0, "backgrounded · %[1]s · %[2]s\n  claude agents             list sessions\n  claude attach %[1]s    open in this terminal\n  claude logs %[1]s      show recent output\n  claude stop %[1]s      stop this session", b.ID, b.Name)
}

// bgSessionFor is the session a start with f's flags makes: the one it
// resumes, under the id it had, or a new one, whose short id is the first
// eight characters of its session id.
func bgSessionFor(s sys, home string, f bgFlags) (bgSession, error) {
	for _, dir := range folders(bgHome(home)) {
		if b, _, err := bgRead(dir); err == nil && f.resume != "" && b.SessionID == f.resume {
			return b, nil
		}
	}
	sid := f.resume
	if sid == "" {
		var r [16]byte
		if _, err := rand.Read(r[:]); err != nil {
			return bgSession{}, err
		}
		r[6], r[8] = r[6]&0x0f|0x40, r[8]&0x3f|0x80 // a version 4 UUID, as claude's ids are
		sid = fmt.Sprintf("%x-%x-%x-%x-%x", r[0:4], r[4:6], r[6:8], r[8:10], r[10:16])
	}
	id := sid
	if len(id) > 8 {
		id = id[:8]
	}
	if planted := s.env("FAKE_CLAUDE_BG_ID"); planted != "" {
		id, sid = planted, planted+strings.TrimPrefix(sid, id)
	}
	return bgSession{ID: id, SessionID: sid, Kind: "background", Name: "session-" + id, State: "done"}, nil
}

// bgStop is claude stop <id>: it ends the session's process and keeps the
// session. A stopped session stops again; an id it holds no session for is
// an error, in claude's words.
func bgStop(s sys, home, id string) (int, bool) {
	dir := filepath.Join(bgHome(home), id)
	if id == "" || id != filepath.Base(id) || !exists(filepath.Join(dir, "session.json")) {
		return say(s.errOut, 1, "No session matching '%s'. Run 'claude agents' to list running sessions.", id)
	}
	if !exists(filepath.Join(dir, "stopped")) {
		tree, pid := firstLine(filepath.Join(dir, "tree")), pidIn(dir)
		if err := os.WriteFile(filepath.Join(dir, "stopped"), nil, 0o600); err != nil {
			return failed(s, err)
		}
		ended(tree, pid)
	}
	return say(s.out, 0, "stopped %s", id)
}
