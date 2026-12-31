package standin

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// tmux stands in for tmux. It starts no server and runs no program: each
// session is a folder under $SKEIN_FAKE_TMUX_DIR/sessions holding the argv,
// folder and environment it was given, and its labels. A session whose
// command line carries --session-id plays a Claude session (session.go);
// kill-session takes it out, ends its process and returns once it is gone.
//
//	SKEIN_FAKE_TMUX_DIR    the sessions, and calls.log, every call but the
//	                       probe's, which go to probe.log
//	<session>/sent         what send-keys typed, a line a call
//	<session>/dead         a status: the pane's process has exited
//	<session>/respawned    the command respawn-pane -k ran in the pane
//	SKEIN_FAKE_TMUX_PREFIX the prefix show-options says, unset as none
//	SKEIN_FAKE_TMUX_FAIL   a word: any call naming it exits 1
//	SKEIN_FAKE_TMUX_PROBE  the status a skein-probe-* pane respawned into a
//	                       command reports once dead:
//	                       7 unless set, as tmux reports it; 0 plays psmux
//	                       v3.4.0
func tmux(s sys, args []string) (int, bool) {
	d := s.env("SKEIN_FAKE_TMUX_DIR")
	if d == "" {
		return say(s.errOut, 2, "SKEIN_FAKE_TMUX_DIR: the fake tmux needs SKEIN_FAKE_TMUX_DIR")
	}
	if err := os.MkdirAll(filepath.Join(d, "sessions"), 0o750); err != nil {
		return failed(s, err)
	}
	line := join(args)
	log := "calls.log" // the launcher's probe is its own log, so calls.log is the agents'
	if strings.Contains(line, "skein-probe-") {
		log = "probe.log"
	}
	if err := appendLine(filepath.Join(d, log), line); err != nil {
		return failed(s, err)
	}
	if w := s.env("SKEIN_FAKE_TMUX_FAIL"); w != "" && strings.Contains(line, w) {
		return say(s.errOut, 1, "fake tmux: told to fail")
	}
	if len(args) == 0 {
		return say(s.errOut, 64, "fake tmux refuses: ")
	}
	t := tmuxCall{s, d, args[1:]}
	switch args[0] {
	case "new-session":
		return t.newSession()
	case "set-option":
		return t.setOption()
	case "has-session":
		if !exists(t.session(target(t.arg(1)))) {
			return say(s.errOut, 1, "can't find session")
		}
		return 0, true
	case "send-keys":
		return t.sendKeys()
	case "attach-session", "switch-client":
		return t.attach(args[0])
	case "show-options":
		return say(t.out, 0, "%s", t.env("SKEIN_FAKE_TMUX_PREFIX"))
	case "capture-pane":
		return t.capturePane()
	case "kill-session":
		return t.killSession()
	case "list-sessions":
		return t.listSessions()
	case "list-panes":
		return t.listPanes()
	case "respawn-pane":
		return t.respawnPane()
	case "-V":
		return say(s.out, 0, "tmux fake")
	}
	return say(s.errOut, 64, "fake tmux refuses: %s", args[0])
}

// tmuxCall is one tmux call: its process, its folder and the arguments after
// its command.
type tmuxCall struct {
	sys
	d    string
	args []string
}

func (t tmuxCall) arg(i int) string {
	if i < len(t.args) {
		return t.args[i]
	}
	return ""
}

// attach plays a client that goes into -t's session: it says so where the
// person sees it, and leaves once what they type ends.
func (t tmuxCall) attach(verb string) (int, bool) {
	name := target(t.arg(1))
	if !exists(t.session(name)) {
		return say(t.errOut, 1, "can't find session: %s", name)
	}
	typed, err := io.ReadAll(t.in)
	if err != nil {
		return failed(t.sys, err)
	}
	said := fmt.Sprintf("%s %s, typed %q", verb, name, typed)
	if t.arg(2) == ";" && t.arg(3) == "display-message" {
		said += "\nshown: " + t.args[len(t.args)-1]
	}
	return say(t.out, 0, "%s", said)
}

func (t tmuxCall) session(name string) string { return filepath.Join(t.d, "sessions", name) }

func (t tmuxCall) all() []string { return folders(filepath.Join(t.d, "sessions")) }

// target is a session target, as has-session and kill-session take one:
// =name or =name:, the exact match.
func target(a string) string { return strings.TrimSuffix(strings.TrimPrefix(a, "="), ":") }

// pane is a pane target's session, as set-option, send-keys and list-panes
// take one. Like tmux 3.8, a bare =name is read as a pane and found nowhere:
// only =name:, the session's current window, reaches the session.
func (t tmuxCall) pane(a string) (string, bool) {
	switch {
	case strings.HasPrefix(a, "=") && strings.HasSuffix(a, ":"):
		return target(a), true
	case strings.HasPrefix(a, "="):
		_, _ = say(t.errOut, 1, "no such session: %s", a)
		return "", false
	}
	return a, true
}

// newFlags is what new-session's flags say: its name, folder and config
// home, its -e lines, and the command line after --.
type newFlags struct {
	name, dir, home string
	env             []string
	argv            []string
}

// parseNew reads new-session's flags as the script did, and the flag it
// refuses, or "".
func (t tmuxCall) parseNew() (newFlags, string) {
	f := newFlags{home: t.env("CLAUDE_CONFIG_DIR")}
	a := t.args
	for len(a) > 0 && a[0] != "--" {
		if a[0] == "-d" {
			a = a[1:]
			continue
		}
		if len(a) < 2 || (a[0] != "-s" && a[0] != "-c" && a[0] != "-e") {
			return f, a[0]
		}
		switch a[0] {
		case "-s":
			f.name = a[1]
		case "-c":
			f.dir = a[1]
		default:
			if v, ok := strings.CutPrefix(a[1], "CLAUDE_CONFIG_DIR="); ok {
				f.home = v
			}
			f.env = append(f.env, a[1]+"\n")
		}
		a = a[2:]
	}
	if len(a) > 0 {
		f.argv = a[1:]
	}
	return f, ""
}

func (t tmuxCall) newSession() (int, bool) {
	f, bad := t.parseNew()
	if bad != "" {
		return say(t.errOut, 64, "fake tmux: new-session: unknown %s", bad)
	}
	name, dir, home, env, a := f.name, f.dir, f.home, f.env, f.argv
	sd := t.session(name)
	if exists(sd) {
		return say(t.errOut, 1, "duplicate session: %s", name)
	}
	argv, sid := "", ""
	for i, v := range a {
		argv += v + "\n"
		if i > 0 && a[i-1] == "--session-id" {
			sid = v
		}
	}
	files := map[string]string{"env": strings.Join(env, ""), "dir": dir + "\n", "argv": argv}
	if err := os.MkdirAll(sd, 0o750); err != nil {
		return failed(t.sys, err)
	}
	for f, body := range files {
		if err := os.WriteFile(filepath.Join(sd, f), []byte(body), 0o600); err != nil {
			return failed(t.sys, err)
		}
	}
	if sid != "" && home != "" {
		if err := play(t.sys, sd, played{home, sid, dir, name}, t.all); err != nil {
			return failed(t.sys, err)
		}
	}
	t.linger()
	return 0, true
}

// lingerBound is the longest new-session lingers, so a stop that waits for
// the call to end is not held for good.
const lingerBound = 8 * time.Second

// linger keeps a new-session running, its session up, while $SKEIN_FAKE_TMUX_DIR
// holds the file linger, for a case that stops the Engine in the middle of a start.
func (t tmuxCall) linger() {
	for end := time.Now().Add(lingerBound); exists(filepath.Join(t.d, "linger")) && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
}

func (t tmuxCall) setOption() (int, bool) {
	if t.arg(0) != "-t" {
		return 64, true
	}
	name, ok := t.pane(t.arg(1))
	if !ok {
		return 1, true
	}
	sd := t.session(name)
	if !exists(sd) {
		return say(t.errOut, 1, "can't find session")
	}
	if err := os.WriteFile(filepath.Join(sd, "opt"+t.arg(2)), []byte(t.arg(3)), 0o600); err != nil {
		return failed(t.sys, err)
	}
	return 0, true
}

// sendKeys appends what was typed at a session's pane to its file sent:
// -t =name: then either -l and the text, or a key's name.
func (t tmuxCall) sendKeys() (int, bool) {
	if t.arg(0) != "-t" {
		return 64, true
	}
	name, ok := t.pane(t.arg(1))
	if !ok {
		return 1, true
	}
	sd := t.session(name)
	if !exists(sd) {
		return say(t.errOut, 1, "can't find session")
	}
	typed := t.args[2:]
	if t.arg(2) == "-l" {
		typed = t.args[3:]
	}
	if err := appendLine(filepath.Join(sd, "sent"), join(typed)); err != nil {
		return failed(t.sys, err)
	}
	return 0, true
}

// capturePane prints what the pane shows: the lines typed into it.
func (t tmuxCall) capturePane() (int, bool) {
	if t.arg(0) != "-p" || t.arg(1) != "-t" {
		return say(t.errOut, 64, "fake tmux refuses: capture-pane %s", join(t.args))
	}
	name, ok := t.pane(t.arg(2))
	if !ok {
		return 1, true
	}
	sd := t.session(name)
	if !exists(sd) {
		return say(t.errOut, 1, "can't find session")
	}
	b, err := os.ReadFile(filepath.Join(sd, "sent")) //nolint:gosec // the stand-in's own folder
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failed(t.sys, err)
	}
	if _, err := t.out.Write(b); err != nil {
		return failed(t.sys, err)
	}
	return 0, true
}

func (t tmuxCall) killSession() (int, bool) {
	sd := t.session(target(t.arg(1)))
	if !exists(sd) {
		return say(t.errOut, 1, "can't find session")
	}
	if err := unplay(sd, t.all); err != nil {
		return failed(t.sys, err)
	}
	return 0, true
}

func (t tmuxCall) listSessions() (int, bool) {
	all := t.all()
	if len(all) == 0 {
		return say(t.errOut, 1, "no server running on /tmp/fake")
	}
	var b strings.Builder
	for _, sd := range all {
		b.WriteString(filepath.Base(sd) + "\t" + firstLine(filepath.Join(sd, "opt@skein-project")) + "\t" + firstLine(filepath.Join(sd, "opt@skein-agent")) + "\n")
	}
	_, _ = t.out.Write([]byte(b.String())) //nolint:errcheck // a reader that stops early is its own test
	return 0, true
}

func (t tmuxCall) listPanes() (int, bool) {
	name, ok := t.pane(t.arg(1))
	if !ok {
		return 1, true
	}
	sd := t.session(name)
	if !exists(sd) {
		return say(t.errOut, 1, "can't find session")
	}
	// The session's @skein-exit follows where it is set, as the launcher's
	// format asks for it; unset, the line is as it was.
	mark := firstLine(filepath.Join(sd, "opt@skein-exit"))
	if mark != "" {
		mark = " " + mark
	}
	if exists(filepath.Join(sd, "dead")) {
		return say(t.out, 0, "1 %s%s", firstLine(filepath.Join(sd, "dead")), mark)
	}
	return say(t.out, 0, "0 %s", mark)
}

// respawnPane plays respawn-pane -k -t <pane> <command>: the pane's command
// is replaced. A skein-probe-* pane's command exits at once, with
// SKEIN_FAKE_TMUX_PROBE's status.
func (t tmuxCall) respawnPane() (int, bool) {
	if t.arg(0) != "-k" || t.arg(1) != "-t" || len(t.args) != 4 {
		return say(t.errOut, 64, "fake tmux: respawn-pane: want -k -t <pane> <command>")
	}
	name, ok := t.pane(t.arg(2))
	if !ok {
		return 1, true
	}
	sd := t.session(name)
	if !exists(sd) {
		return say(t.errOut, 1, "can't find session")
	}
	if err := os.WriteFile(filepath.Join(sd, "respawned"), []byte(t.arg(3)+"\n"), 0o600); err != nil {
		return failed(t.sys, err)
	}
	if !strings.HasPrefix(name, "skein-probe-") {
		return 0, true
	}
	probe := t.env("SKEIN_FAKE_TMUX_PROBE")
	if probe == "" {
		probe = "7"
	}
	if err := os.WriteFile(filepath.Join(sd, "dead"), []byte(probe+"\n"), 0o600); err != nil {
		return failed(t.sys, err)
	}
	return 0, true
}
