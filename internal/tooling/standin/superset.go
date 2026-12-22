package standin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// superset stands in for Superset's CLI. It talks to no host and runs no
// program: each workspace is a folder under $SKEIN_FAKE_SUPERSET_DIR/ws
// holding its name, project, tag and type, and each terminal a folder in it
// holding the command line it was given. A terminal create opens a pane of
// the desktop to show it, as Superset's does at times, and terminals close
// leaves that pane behind, dead: panes close ends both. A terminal whose
// command line carries --session-id (or --resume) plays a Claude session
// (session.go), with CLAUDE_CONFIG_DIR=… on the line, or the caller's, as
// its home; terminals close, panes close and workspaces archive take it out
// and end its process (X-162).
//
//	SKEIN_FAKE_SUPERSET_DIR     the workspaces, and calls.log, every call
//	projects.json               what projects list prints; acme and tidy
//	                            when it is missing
//	ws/<id>/path                a folder: workspaces list prints it as the
//	                            workspace's worktreePath, as Superset's does
//	ws/<id>/terms/<t>/dead      an exit status: the terminal has exited
//	ws/<id>/panes/<p>           a pane of the desktop, holding its terminal's id
//	ws/<id>/lost/<t>            a terminal a restart ended: the line that brings
//	                            its agent back, or empty for a plain shell
//	SKEIN_FAKE_SUPERSET_FAIL    a word: any call naming it exits 1
//	SKEIN_FAKE_SUPERSET_EMPTY   set: workspaces list answers [], as a host
//	                            that is restarting may
//	SKEIN_FAKE_SUPERSET_UNLISTED set: terminals list answers none, as
//	                            Superset 1.40.0 did for a session that ran
//	SKEIN_FAKE_SUPERSET_ENDED   set: a restart's terminals stay listed, ended
//	SKEIN_FAKE_SUPERSET_NOPANE  set: a terminal create opens no pane, as
//	                            Superset 1.38's mostly doesn't
//
// workspaces create --session makes a workspace of type session, with no
// project and no checkout, and refuses --tag without --project, as Superset
// does; workspaces update <id> --tag sets its tag. Their shapes are
// Superset 1.40.0's (#648): a session workspace lists with
// "projectId":null, ~/.superset/sessions/<name> as worktreePath and
// "branch":"main", and its tags as one string, as every workspace's; update
// answers with the workspace, its tags a list.
func superset(s sys, args []string) (int, bool) {
	d := s.env("SKEIN_FAKE_SUPERSET_DIR")
	if d == "" {
		return say(s.errOut, 2, "SKEIN_FAKE_SUPERSET_DIR: the fake superset needs SKEIN_FAKE_SUPERSET_DIR")
	}
	if err := os.MkdirAll(filepath.Join(d, "ws"), 0o750); err != nil {
		return failed(s, err)
	}
	line := join(args)
	if err := appendLine(filepath.Join(d, "calls.log"), line); err != nil {
		return failed(s, err)
	}
	if w := s.env("SKEIN_FAKE_SUPERSET_FAIL"); w != "" && strings.Contains(line, w) {
		return say(s.errOut, 1, "fake superset: told to fail")
	}
	c, code := parseSuperset(s, d, args)
	if code >= 0 {
		return code, true
	}
	if h, ok := supersetCalls[c.sub]; ok {
		return h(c)
	}
	return say(s.errOut, 64, "fake superset refuses: %s", c.sub)
}

// supersetCall is one Superset call: its process, its folder, its command
// ("workspaces list") and its flags.
type supersetCall struct {
	sys
	d, sub                                        string
	ws, term, pane, name, proj, tag, cwd, command string
	checkout, id, text                            string
	keep, session                                 bool
}

// parseSuperset reads args as the script did, and is the call, or the code
// a call it refuses ends with (-1 when none).
func parseSuperset(s sys, d string, args []string) (supersetCall, int) {
	c := supersetCall{sys: s, d: d, checkout: "worktree"}
	switch {
	case len(args) > 0 && args[0] == snapshotCall:
		c.sub, args = snapshotCall, args[1:]
	case len(args) > 1:
		c.sub, args = args[0]+" "+args[1], args[2:]
	case len(args) == 1:
		c.sub, args = args[0]+" ", nil
	}
	value := map[string]*string{"--workspace": &c.ws, "--terminal": &c.term, "--pane": &c.pane, "--name": &c.name,
		"--project": &c.proj, "--tag": &c.tag, "--cwd": &c.cwd, "--command": &c.command, "--checkout": &c.checkout}
	for len(args) > 0 {
		a := args[0]
		switch {
		case a == "--local", a == "--json":
			args = args[1:]
		case a == "--keep-terminal":
			c.keep, args = true, args[1:]
		case a == "--session":
			c.session, args = true, args[1:]
		case a == "--text" && len(args) > 1:
			c.text, args = args[1], args[2:]
		case a == "--keys" && len(args) > 1 && args[1] == "enter":
			args = args[2:]
		case value[a] != nil && len(args) > 1:
			*value[a], args = args[1], args[2:]
		case strings.HasPrefix(a, "-"):
			_, _ = say(s.errOut, 64, "fake superset: unknown %s", a)
			return c, 64
		default:
			c.id, args = a, args[1:]
		}
	}
	return c, -1
}

// snapshotCall is the one command of a single word.
const snapshotCall = "snapshot"

// supersetCalls is each command's handler.
var supersetCalls = map[string]func(supersetCall) (int, bool){ //nolint:gochecknoglobals // a table, never written
	"projects list":      supersetCall.projects,
	"workspaces create":  supersetCall.create,
	"workspaces list":    supersetCall.list,
	"workspaces update":  supersetCall.update,
	"workspaces archive": supersetCall.archive,
	"workspaces open":    supersetCall.open,
	"terminals create":   supersetCall.termCreate,
	"terminals list":     supersetCall.termList,
	"terminals close":    supersetCall.termClose,
	"terminals send":     supersetCall.termSend,
	"terminals read":     supersetCall.termRead,
	"panes list":         supersetCall.paneList,
	"panes close":        supersetCall.paneClose,
	"panes new-tab":      supersetCall.newTab,
	"snapshot":           supersetCall.snapshot,
	"fake restart":       supersetCall.restart,
	"fake click":         supersetCall.click,
}

func (c supersetCall) w(id string) string { return filepath.Join(c.d, "ws", id) }

// terms is every terminal of every workspace, the sessions a home's list is
// written from.
func (c supersetCall) terms() []string {
	var out []string
	for _, w := range folders(filepath.Join(c.d, "ws")) {
		out = append(out, folders(filepath.Join(w, "terms"))...)
	}
	return out
}

// next is the counter name's next number.
func (c supersetCall) next(name string) (int, error) {
	n, _ := strconv.Atoi(firstLine(filepath.Join(c.d, name))) //nolint:errcheck // no counter yet is 0, as the script read it
	n++
	return n, os.WriteFile(filepath.Join(c.d, name), []byte(strconv.Itoa(n)+"\n"), 0o600)
}

func (c supersetCall) notFound(id string) (int, bool) {
	return say(c.errOut, 1, "Error: Workspace not found on host fake: %s", id)
}

// print writes text to stdout and ends the call 0.
func (c supersetCall) print(format string, a ...any) (int, bool) { return say(c.out, 0, format, a...) }

// wsJSON is a workspace as list prints it, or with asList its tags a list,
// as update prints them.
func wsJSON(w string, asList bool) string {
	id := filepath.Base(w)
	name, proj, tag, typ := firstLine(filepath.Join(w, "name")), firstLine(filepath.Join(w, "project")), firstLine(filepath.Join(w, "tag")), firstLine(filepath.Join(w, "type"))
	wp := firstLine(filepath.Join(w, "path"))
	pj := jsonString(proj)
	extra := ""
	if typ == "session" {
		pj, extra = "null", `,"branch":"main"`
	}
	tags := jsonString(tag)
	if asList {
		tags = "[]"
		if tag != "" {
			tags = `[` + jsonString(tag) + `]`
		}
	}
	path := ""
	if wp != "" {
		path = `,"worktreePath":` + jsonString(wp)
	}
	return fmt.Sprintf(`{"id":"%s","projectId":%s,"name":%s,"type":"%s","tags":%s%s%s,"archivedAt":null}`, id, pj, jsonString(name), typ, tags, path, extra)
}

func (c supersetCall) projects() (int, bool) {
	if b, err := os.ReadFile(filepath.Join(c.d, "projects.json")); err == nil {
		_, _ = c.out.Write(b) //nolint:errcheck // a reader that stops early is its own test
		return 0, true
	}
	return c.print(`[{"name":"acme","id":"a0000000-0000-4000-8000-000000000001","path":"/w/acme"},{"name":"tidy","id":"a0000000-0000-4000-8000-000000000002","path":"/w/tidy"}]`)
}

func (c supersetCall) create() (int, bool) {
	if c.tag != "" && c.proj == "" {
		return say(c.errOut, 1, "Error: --tag requires --project")
	}
	n, err := c.next("ws.n")
	if err != nil {
		return failed(c.sys, err)
	}
	w := c.w(fmt.Sprintf("00000000-0000-4000-8000-%012d", n))
	typ := "worktree"
	files := map[string]string{"name": c.name, "project": c.proj, "tag": c.tag}
	switch {
	case c.session:
		typ, files["path"] = "session", "~/.superset/sessions/"+c.name
	case c.checkout == "local":
		typ = "local"
	}
	files["type"] = typ
	if err := os.MkdirAll(filepath.Join(w, "terms"), 0o750); err != nil {
		return failed(c.sys, err)
	}
	for f, v := range files {
		if err := os.WriteFile(filepath.Join(w, f), []byte(v+"\n"), 0o600); err != nil {
			return failed(c.sys, err)
		}
	}
	return c.print(`{"workspace":%s,"terminals":[],"agents":[],"alreadyExists":false}`, wsJSON(w, false))
}

func (c supersetCall) list() (int, bool) {
	if c.env("SKEIN_FAKE_SUPERSET_EMPTY") != "" {
		return c.print("[]")
	}
	var ws []string
	for _, w := range folders(filepath.Join(c.d, "ws")) {
		if c.tag == "" || firstLine(filepath.Join(w, "tag")) == c.tag {
			ws = append(ws, wsJSON(w, false))
		}
	}
	return c.print("[%s]", strings.Join(ws, ","))
}

func (c supersetCall) update() (int, bool) {
	w := c.w(c.id)
	if !exists(w) {
		return c.notFound(c.id)
	}
	if c.tag != "" {
		if err := os.WriteFile(filepath.Join(w, "tag"), []byte(c.tag+"\n"), 0o600); err != nil {
			return failed(c.sys, err)
		}
	}
	return c.print("%s", wsJSON(w, true))
}

func (c supersetCall) archive() (int, bool) {
	w := c.w(c.id)
	if exists(w) {
		terms := folders(filepath.Join(w, "terms"))
		var homes, trees []string
		var pids []int
		for _, t := range terms {
			homes, trees = append(homes, firstLine(filepath.Join(t, "home"))), append(trees, firstLine(filepath.Join(t, "tree")))
			pids = append(pids, pidIn(t))
		}
		if err := os.RemoveAll(w); err != nil {
			return failed(c.sys, err)
		}
		for _, h := range homes {
			if h == "" {
				continue
			}
			if err := regen(h, c.terms()); err != nil {
				return failed(c.sys, err)
			}
		}
		for i, id := range trees {
			ended(id, pids[i])
		}
	}
	return c.print(`{"deleted":["%s"],"warnings":[]}`, c.id)
}

func (c supersetCall) open() (int, bool) {
	if !exists(c.w(c.id)) {
		return c.notFound(c.id)
	}
	return c.print(`{"id":"%s","url":"superset://v2-workspace/%s"}`, c.id, c.id)
}

// The session id and config home on a terminal's command line, as the
// script's sed found them: the last of each.
var (
	sessionIDOn = regexp.MustCompile(`.*--session-id ([0-9a-f-]*)`)
	resumeOn    = regexp.MustCompile(`.*--resume ([0-9a-f-]*)`)
	homeOn      = regexp.MustCompile(`.* CLAUDE_CONFIG_DIR=([^ ']*)`)
)

// on is the first group of re in line, "" when it does not match.
func on(re *regexp.Regexp, line string) string {
	if m := re.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

func (c supersetCall) termCreate() (int, bool) {
	w := c.w(c.ws)
	if !exists(w) {
		return c.notFound(c.ws)
	}
	n, err := c.next("term.n")
	if err != nil {
		return failed(c.sys, err)
	}
	tid := fmt.Sprintf("10000000-0000-4000-8000-%012d", n)
	t := filepath.Join(w, "terms", tid)
	if err := os.MkdirAll(t, 0o750); err != nil {
		return failed(c.sys, err)
	}
	for f, v := range map[string]string{"command": c.command, "cwd": c.cwd} {
		if err := os.WriteFile(filepath.Join(t, f), []byte(v+"\n"), 0o600); err != nil {
			return failed(c.sys, err)
		}
	}
	sid := on(sessionIDOn, c.command)
	if sid == "" {
		sid = on(resumeOn, c.command)
	}
	home := on(homeOn, c.command)
	if home == "" {
		home = c.env("CLAUDE_CONFIG_DIR")
	}
	if sid != "" && home != "" {
		if err := play(c.sys, t, played{home, sid, c.cwd, firstLine(filepath.Join(w, "name"))}, c.terms); err != nil {
			return failed(c.sys, err)
		}
	}
	if c.env("SKEIN_FAKE_SUPERSET_NOPANE") == "" {
		if err := c.addPane(w, tid); err != nil {
			return failed(c.sys, err)
		}
	}
	return c.print(`{"terminalId":"%s","status":"active"}`, tid)
}

// addPane opens a pane of the desktop in workspace w, showing terminal tid,
// and is its id.
func (c supersetCall) addPane(w, tid string) error {
	_, err := c.newPane(w, tid)
	return err
}

func (c supersetCall) newPane(w, tid string) (string, error) {
	n, err := c.next("pane.n")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(w, "panes"), 0o750); err != nil {
		return "", err
	}
	p := "pane-" + strconv.Itoa(n)
	return p, os.WriteFile(filepath.Join(w, "panes", p), []byte(tid+"\n"), 0o600)
}

func (c supersetCall) termList() (int, bool) {
	w := c.w(c.ws)
	if !exists(w) {
		return c.notFound(c.ws)
	}
	var ss []string
	for _, t := range folders(filepath.Join(w, "terms")) {
		if c.env("SKEIN_FAKE_SUPERSET_UNLISTED") != "" {
			break
		}
		ex, code := "false", "0"
		if exists(filepath.Join(t, "dead")) {
			ex, code = "true", firstLine(filepath.Join(t, "dead"))
		}
		ss = append(ss, fmt.Sprintf(`{"terminalId":"%s","workspaceId":"%s","exited":%s,"exitCode":%s}`, filepath.Base(t), c.ws, ex, code))
	}
	return c.print(`{"sessions":[%s]}`, strings.Join(ss, ","))
}

func (c supersetCall) termClose() (int, bool) {
	w := c.w(c.ws)
	if !exists(w) {
		return c.notFound(c.ws)
	}
	if err := unplay(filepath.Join(w, "terms", c.term), c.terms); err != nil {
		return failed(c.sys, err)
	}
	if err := os.RemoveAll(filepath.Join(w, "lost", c.term)); err != nil {
		return failed(c.sys, err)
	}
	return c.print(`{"terminalId":"%s","status":"disposed"}`, c.term)
}

// restart is no command of Superset's: it plays the machine's restart. Every
// terminal ends and is listed no more, or as ended where the environment says
// so, and its pane stays. Superset knows
// which agent ran in one only where its own hook told it, and the hook says
// nothing of the session in one started through the launcher's own script.
func (c supersetCall) restart() (int, bool) {
	for _, t := range c.terms() {
		line, lost := firstLine(filepath.Join(t, "command")), filepath.Join(filepath.Dir(filepath.Dir(t)), "lost")
		if !strings.Contains(line, "claude ") || strings.Contains(line, "/agent.sh") || strings.Contains(line, `\agent.sh`) {
			line = ""
		}
		if err := unplay(t, c.terms); err != nil {
			return failed(c.sys, err)
		}
		if err := os.MkdirAll(lost, 0o750); err != nil {
			return failed(c.sys, err)
		}
		if err := os.WriteFile(filepath.Join(lost, filepath.Base(t)), []byte(line+"\n"), 0o600); err != nil {
			return failed(c.sys, err)
		}
		if c.env("SKEIN_FAKE_SUPERSET_ENDED") == "" {
			continue
		}
		if err := os.MkdirAll(t, 0o750); err != nil {
			return failed(c.sys, err)
		}
		if err := os.WriteFile(filepath.Join(t, "dead"), []byte("137\n"), 0o600); err != nil {
			return failed(c.sys, err)
		}
	}
	return 0, true
}

// click is no command either: a person opens the tab of --pane. A terminal
// that runs is shown and one closed on purpose stays gone. One a restart
// ended comes back, as Superset's code of December 2026 has it: its agent in
// a new terminal, which takes the pane, or else a shell under its old id.
func (c supersetCall) click() (int, bool) {
	w := c.w(c.ws)
	pane := filepath.Join(w, "panes", c.pane)
	tid := firstLine(pane)
	lost := filepath.Join(w, "lost", tid)
	if tid == "" || !exists(lost) {
		return 0, true
	}
	if err := os.RemoveAll(filepath.Join(w, "terms", tid)); err != nil {
		return failed(c.sys, err)
	}
	line := firstLine(lost)
	if err := os.Remove(lost); err != nil {
		return failed(c.sys, err)
	}
	if line != "" {
		n, err := c.next("term.n")
		if err != nil {
			return failed(c.sys, err)
		}
		tid = fmt.Sprintf("10000000-0000-4000-8000-%012d", n)
	}
	t := filepath.Join(w, "terms", tid)
	if err := os.MkdirAll(t, 0o750); err != nil {
		return failed(c.sys, err)
	}
	if err := os.WriteFile(filepath.Join(t, "command"), []byte(line+"\n"), 0o600); err != nil {
		return failed(c.sys, err)
	}
	if err := os.WriteFile(pane, []byte(tid+"\n"), 0o600); err != nil {
		return failed(c.sys, err)
	}
	return 0, true
}

func (c supersetCall) termSend() (int, bool) {
	term := filepath.Join(c.w(c.ws), "terms", c.term)
	if !exists(term) {
		return c.notFound(c.ws)
	}
	if c.text == "" {
		return 0, true
	}
	if err := appendLine(filepath.Join(term, "sent"), c.text); err != nil {
		return failed(c.sys, err)
	}
	return 0, true
}

// termRead is what the terminal shows: the lines typed into it.
func (c supersetCall) termRead() (int, bool) {
	term := filepath.Join(c.w(c.ws), "terms", c.term)
	if !exists(term) {
		return c.notFound(c.ws)
	}
	b, err := os.ReadFile(filepath.Join(term, "sent")) //nolint:gosec // the stand-in's own folder
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failed(c.sys, err)
	}
	return c.print(`{"terminalId":"%s","text":%s}`, c.term, jsonString(string(b)))
}

// panes is every pane file of workspace w, by name, as a shell's glob lists them.
func panes(w string) []string {
	es, err := os.ReadDir(filepath.Join(w, "panes"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func (c supersetCall) paneList() (int, bool) {
	w := c.w(c.ws)
	if !exists(w) {
		return c.notFound(c.ws)
	}
	var tabs []string
	for _, p := range panes(w) {
		tabs = append(tabs, fmt.Sprintf(`{"id":"tab-%s","panes":[{"id":"%s","kind":"terminal","terminalId":"%s"}]}`, p, p, firstLine(filepath.Join(w, "panes", p))))
	}
	return c.print(`{"activeTabId":null,"tabs":[%s]}`, strings.Join(tabs, ","))
}

func (c supersetCall) paneClose() (int, bool) {
	w := c.w(c.ws)
	if !exists(w) {
		return c.notFound(c.ws)
	}
	p := filepath.Join(w, "panes", c.pane)
	if !exists(p) {
		return say(c.errOut, 1, "Error: Pane not found: %s", c.pane)
	}
	t := firstLine(p)
	if err := os.Remove(p); err != nil {
		return failed(c.sys, err)
	}
	if !c.keep && t != "" {
		if err := unplay(filepath.Join(w, "terms", t), c.terms); err != nil {
			return failed(c.sys, err)
		}
	}
	return c.print(`{"paneId":"%s","closed":true}`, c.pane)
}

func (c supersetCall) newTab() (int, bool) {
	w := c.w(c.ws)
	if !exists(w) {
		return c.notFound(c.ws)
	}
	if c.term == "" {
		return say(c.errOut, 64, "fake superset refuses a new-tab with no --terminal")
	}
	p, err := c.newPane(w, c.term)
	if err != nil {
		return failed(c.sys, err)
	}
	return c.print(`{"paneId":"%s"}`, p)
}

func (c supersetCall) snapshot() (int, bool) {
	var ws []string
	for _, w := range folders(filepath.Join(c.d, "ws")) {
		var ts []string
		for _, t := range folders(filepath.Join(w, "terms")) {
			if !exists(filepath.Join(t, "dead")) {
				ts = append(ts, fmt.Sprintf(`{"id":"%s","agent":null}`, filepath.Base(t)))
			}
		}
		ws = append(ws, fmt.Sprintf(`{"id":"%s","name":%s,"terminals":[%s]}`, filepath.Base(w), jsonString(firstLine(filepath.Join(w, "name"))), strings.Join(ts, ",")))
	}
	return c.print(`{"workspaces":[%s]}`, strings.Join(ws, ","))
}
