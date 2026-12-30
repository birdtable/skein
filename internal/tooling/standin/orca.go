package standin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// orca stands in for Orca's CLI, its answers as Orca 1.4.259 printed them on
// Windows. It opens no app and runs no command: each terminal is a folder
// under $SKEIN_FAKE_ORCA_DIR/term named by its handle, holding what it was
// made with and the pid of a hold that plays its shell (session.go). A
// terminal whose command is a file skein wrote is read as that file's lines,
// and the file is removed, as it removes itself once it runs: one carrying
// --session-id (or --resume) plays a Claude session.
//
//	SKEIN_FAKE_ORCA_DIR     the terminals, and calls.log, every call
//	folders                 the folders Orca knows, a line each; every folder
//	                        when it is missing
//	term/<handle>/dead      an exit status: the terminal's program has ended,
//	                        so list leaves it out and show has it disconnected
//	term/<handle>/shellless a tab brought back with no shell, as Orca 1.4.328
//	                        on Linux answers: list says exited, show says
//	                        unverifiable, and memory names no process
//	term/<handle>/unopened  a tab nobody opened since the restart: Orca lists
//	                        and shows no terminal for it
//	term/<handle>/typed     someone typed in it, so it printed a minute on;
//	                        unclocked, Orca says no time it last printed
//	SKEIN_FAKE_ORCA_DOWN    set: Orca is not running, runtime_unavailable
//	SKEIN_FAKE_ORCA_HOST    the terminal host's verdict, live when unset
//	SKEIN_FAKE_ORCA_FAIL    a word: any call naming it is runtime_error
//	SKEIN_FAKE_ORCA_SOURCE  what terminal read says it read, screen when unset
//	SKEIN_FAKE_ORCA_CUT     set: terminal list says it is truncated
//	SKEIN_FAKE_ORCA_BARE    set: a restart brings each tab back shellless, list
//	                        giving it this verdict
//	SKEIN_FAKE_ORCA_MUTE    set: terminal create makes its terminal and prints
//	                        nothing, as one cut off before its answer
func orca(s sys, args []string) (int, bool) {
	d := s.env("SKEIN_FAKE_ORCA_DIR")
	if d == "" {
		return say(s.errOut, 2, "SKEIN_FAKE_ORCA_DIR: the fake orca needs SKEIN_FAKE_ORCA_DIR")
	}
	if err := os.MkdirAll(filepath.Join(d, "term"), 0o750); err != nil {
		return failed(s, err)
	}
	line := join(args)
	if err := appendLine(filepath.Join(d, "calls.log"), line); err != nil {
		return failed(s, err)
	}
	c := orcaCall{sys: s, d: d, flags: map[string]string{}}
	if len(args) < 2 {
		return say(s.errOut, 64, "fake orca refuses: %s", line)
	}
	c.sub, args = args[0]+" "+args[1], args[2:]
	for len(args) > 0 {
		switch {
		case slices.Contains(orcaSwitches, args[0]):
			args = args[1:]
		case slices.Contains(orcaValues, args[0]) && len(args) > 1:
			c.flags[args[0]], args = args[1], args[2:]
		default:
			return say(s.errOut, 64, "fake orca: unknown %s", args[0])
		}
	}
	h, ok := orcaCalls[c.sub]
	switch {
	case !ok:
		return say(s.errOut, 64, "fake orca refuses: %s", c.sub)
	case s.env("SKEIN_FAKE_ORCA_DOWN") != "":
		return c.refuse("runtime_unavailable", "Could not read Orca runtime metadata. Start the Orca app first.")
	case s.env("SKEIN_FAKE_ORCA_FAIL") != "" && strings.Contains(line, s.env("SKEIN_FAKE_ORCA_FAIL")):
		return c.refuse("runtime_error", "fake orca: told to fail")
	}
	return h(c)
}

// What more than one answer or terminal folder names.
const (
	orcaFolder   = "worktree"
	orcaHandle   = "handle"
	orcaTerminal = "terminal"
	orcaHere     = "local"
	orcaTab      = "tab"
	orcaLeaf     = "leaf"
	orcaTitle    = "title"
	orcaFake     = "fake" // the id of whatever the stand-in made up
)

// The flags the stand-in takes: any other is refused, so a call the real
// orca was never seen to take is red.
var (
	orcaSwitches = []string{"--json", "--enter", "--screen"}                                                                                              //nolint:gochecknoglobals // a table, never written
	orcaValues   = []string{"--worktree", "--title", "--command", "--shell", "--terminal", "--text", "--limit", "--for", "--timeout-ms", "--environment"} //nolint:gochecknoglobals // a table, never written
)

// orcaCalls is each command's handler.
var orcaCalls = map[string]func(orcaCall) (int, bool){ //nolint:gochecknoglobals // a table, never written
	"terminal-daemon status": orcaCall.host,
	"terminal create":        orcaCall.create,
	"terminal list":          orcaCall.list,
	"terminal show":          orcaCall.show,
	"terminal send":          orcaCall.send,
	"terminal read":          orcaCall.read,
	"terminal wait":          orcaCall.wait,
	"terminal close":         orcaCall.close,
	"diagnostics memory":     orcaCall.memory,
	"fake restart":           orcaCall.restart,
}

// orcaCall is one call: its process, its folder, its command and its flags.
type orcaCall struct {
	sys
	d, sub string
	flags  map[string]string
}

// answer prints result as Orca wraps one, and ends the call 0.
func (c orcaCall) answer(result map[string]any) (int, bool) {
	return c.print(0, map[string]any{"id": orcaFake, "ok": true, "result": result, "_meta": map[string]any{"runtimeId": "fake-runtime"}})
}

// refuse prints an error as Orca wraps one, on stdout, and ends the call 1.
func (c orcaCall) refuse(code, message string) (int, bool) {
	return c.print(1, map[string]any{"id": orcaFake, "ok": false, "error": map[string]any{"code": code, "message": message}, "_meta": map[string]any{"runtimeId": nil}})
}

func (c orcaCall) print(code int, v any) (int, bool) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return failed(c.sys, err)
	}
	return say(c.out, code, "%s", b)
}

func (c orcaCall) host() (int, bool) {
	verdict := c.env("SKEIN_FAKE_ORCA_HOST")
	if verdict == "" {
		verdict = "live"
	}
	return c.answer(map[string]any{"severed": nil, "daemon": map[string]any{"verdict": verdict, "pid": os.Getppid(), "detail": "it answered its health check"}})
}

// terms is every terminal's folder.
func (c orcaCall) terms() []string { return folders(filepath.Join(c.d, "term")) }

// known is whether Orca has the folder at path.
func (c orcaCall) known(path string) bool {
	b, err := os.ReadFile(filepath.Join(c.d, "folders"))
	return err != nil || slices.Contains(strings.Split(strings.TrimSpace(string(b)), "\n"), path)
}

func (c orcaCall) create() (int, bool) {
	dir, isPath := strings.CutPrefix(c.flags["--worktree"], "path:")
	if !isPath || !c.known(dir) {
		return c.refuse("selector_not_found", "selector_not_found")
	}
	counter := filepath.Join(c.d, "term.n")
	n, _ := strconv.Atoi(firstLine(counter)) //nolint:errcheck // no counter yet is 0
	n++
	if err := os.WriteFile(counter, []byte(strconv.Itoa(n)+"\n"), 0o600); err != nil {
		return failed(c.sys, err)
	}
	handle := orcaHandleOf(n)
	t := filepath.Join(c.d, "term", handle)
	if err := os.MkdirAll(t, 0o750); err != nil {
		return failed(c.sys, err)
	}
	for f, v := range map[string]string{orcaTitle: c.flags["--title"], orcaFolder: dir, "shell": c.flags["--shell"], "command": c.flags["--command"],
		"incarnation": fmt.Sprintf("20000000-0000-4000-8000-%012d", n),
		orcaTab:       fmt.Sprintf("30000000-0000-4000-8000-%012d", n), orcaLeaf: fmt.Sprintf("40000000-0000-4000-8000-%012d", n)} {
		if err := os.WriteFile(filepath.Join(t, f), []byte(v+"\n"), 0o600); err != nil {
			return failed(c.sys, err)
		}
	}
	if err := c.run(t, dir); err != nil {
		return failed(c.sys, err)
	}
	if c.env("SKEIN_FAKE_ORCA_MUTE") != "" {
		return 1, true
	}
	row := c.row(t)
	row["processId"], row["surface"], row["paneKey"] = pidIn(t), "background", paneKey(t)
	return c.answer(map[string]any{orcaTerminal: row})
}

// run plays the command of the terminal in t: the start file it names is
// kept as "started" and removed, and a session id in it is a Claude session.
func (c orcaCall) run(t, dir string) error {
	text := c.flags["--command"]
	if file := strings.Trim(strings.TrimPrefix(text, "exec /bin/sh "), `"'`); filepath.IsAbs(file) {
		b, err := os.ReadFile(file) //nolint:gosec // G304: the start file the call names, as the shell reads it
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(t, "started"), b, 0o600); err != nil { //nolint:gosec // G703: a file of the stand-in's own folder
			return err
		}
		if err := os.Remove(file); err != nil {
			return err
		}
		text = string(b)
	}
	sid := on(sessionIDOn, text)
	if sid == "" {
		sid = on(resumeOn, text)
	}
	home := on(homeOn, " "+text)
	if home == "" {
		home = c.env("CLAUDE_CONFIG_DIR")
	}
	if sid != "" && home != "" {
		return play(c.sys, t, played{home, sid, dir, firstLine(filepath.Join(t, orcaTitle))}, c.terms)
	}
	_, err := begin(c.sys, t)
	return err
}

// row is the terminal in t as list and show print it.
func (c orcaCall) row(t string) map[string]any {
	live := !exists(filepath.Join(t, "dead"))
	var printed any // when it last printed: a second after it began, or a minute where someone typed in it
	if i, err := os.Stat(filepath.Join(t, "pid")); err == nil && !exists(filepath.Join(t, "unclocked")) {
		at := i.ModTime().Add(time.Second)
		if exists(filepath.Join(t, "typed")) {
			at = at.Add(time.Minute)
		}
		printed = at.UnixMilli()
	}
	var incarnation any = firstLine(filepath.Join(t, "incarnation"))
	verdict := "live"
	if exists(filepath.Join(t, "shellless")) {
		live, printed, incarnation, verdict = false, nil, nil, firstLine(filepath.Join(t, "shellless"))
	}
	return map[string]any{"lastOutputAt": printed, orcaHandle: filepath.Base(t), "incarnationId": incarnation, "orphaned": false, "verdict": verdict,
		"worktreePath": firstLine(filepath.Join(t, orcaFolder)), orcaTitle: firstLine(filepath.Join(t, orcaTitle)),
		"tabId": firstLine(filepath.Join(t, orcaTab)), "leafId": firstLine(filepath.Join(t, orcaLeaf)),
		"connected": live, "writable": live, "executionHostId": orcaHere}
}

func orcaHandleOf(n int) string { return fmt.Sprintf("term_10000000-0000-4000-8000-%012d", n) }

// paneKey is the tab and the leaf of the terminal in t, as Orca joins them.
func paneKey(t string) string {
	return firstLine(filepath.Join(t, orcaTab)) + ":" + firstLine(filepath.Join(t, orcaLeaf))
}

// memory is diagnostics memory, of which only each terminal's pid is played.
func (c orcaCall) memory() (int, bool) {
	rows := []map[string]any{}
	for _, t := range c.terms() {
		if !exists(filepath.Join(t, "dead")) && !exists(filepath.Join(t, "unopened")) && !exists(filepath.Join(t, "shellless")) {
			rows = append(rows, map[string]any{"sessionId": orcaFake, "paneKey": paneKey(t), "pid": pidIn(t)})
		}
	}
	return c.answer(map[string]any{"worktrees": []map[string]any{{"worktreeId": orcaFake, "sessions": rows}}})
}

// restart is no command of Orca's: it plays the machine's restart. Every
// terminal's program ends, and each tab comes back as Orca 1.4.259 brought
// back one with no agent on record: its tab and leaf the same, its handle,
// incarnation and shell new.
func (c orcaCall) restart() (int, bool) {
	for i, t := range c.terms() {
		kept := map[string]string{"incarnation": fmt.Sprintf("50000000-0000-4000-8000-%012d", pidIn(t)), orcaTitle: "", orcaFolder: "", orcaTab: "", orcaLeaf: ""}
		for f, v := range kept {
			if v == "" {
				kept[f] = firstLine(filepath.Join(t, f))
			}
		}
		if err := unplay(t, c.terms); err != nil {
			return failed(c.sys, err)
		}
		fresh := filepath.Join(c.d, "term", orcaHandleOf(900000+i+pidOr(firstLine(filepath.Join(c.d, "term.n")))*1000))
		if err := os.MkdirAll(fresh, 0o750); err != nil {
			return failed(c.sys, err)
		}
		for f, v := range kept {
			if err := os.WriteFile(filepath.Join(fresh, f), []byte(v+"\n"), 0o600); err != nil {
				return failed(c.sys, err)
			}
		}
		if err := c.reopen(fresh); err != nil {
			return failed(c.sys, err)
		}
	}
	return c.answer(map[string]any{})
}

// reopen is the tab in t after a restart: a new shell in it, or none.
func (c orcaCall) reopen(t string) error {
	if verdict := c.env("SKEIN_FAKE_ORCA_BARE"); verdict != "" {
		return os.WriteFile(filepath.Join(t, "shellless"), []byte(verdict+"\n"), 0o600)
	}
	_, err := begin(c.sys, t)
	return err
}

func pidOr(s string) int {
	n, _ := strconv.Atoi(s) //nolint:errcheck // no number is 0
	return n
}

func (c orcaCall) list() (int, bool) {
	rows := []map[string]any{}
	for _, t := range c.terms() {
		if !exists(filepath.Join(t, "dead")) && !exists(filepath.Join(t, "unopened")) {
			rows = append(rows, c.row(t))
		}
	}
	return c.answer(map[string]any{"terminals": rows, "totalCount": len(rows), "truncated": c.env("SKEIN_FAKE_ORCA_CUT") != ""})
}

// term is the folder of the terminal the call names, "" for one Orca has no
// longer: it has forgotten the handle, as after its host ended.
func (c orcaCall) term() string {
	t := filepath.Join(c.d, "term", filepath.Base(c.flags["--terminal"]))
	if c.flags["--terminal"] == "" || !exists(t) || exists(filepath.Join(t, "unopened")) {
		return ""
	}
	return t
}

func (c orcaCall) stale() (int, bool) {
	return c.refuse("terminal_handle_stale", "terminal_handle_stale")
}

func (c orcaCall) show() (int, bool) {
	t := c.term()
	if t == "" {
		return c.stale()
	}
	row := c.row(t)
	if exists(filepath.Join(t, "shellless")) {
		row["verdict"] = "unverifiable"
	}
	return c.answer(map[string]any{orcaTerminal: row})
}

func (c orcaCall) send() (int, bool) {
	t := c.term()
	if t == "" || exists(filepath.Join(t, "dead")) {
		return c.stale()
	}
	if err := appendLine(filepath.Join(t, "typed"), c.flags["--text"]); err != nil {
		return failed(c.sys, err)
	}
	return c.answer(map[string]any{"send": map[string]any{orcaHandle: filepath.Base(t), "accepted": true, "bytesWritten": len(c.flags["--text"])}})
}

// read is terminal read --screen: the lines typed stand for what the pane shows.
func (c orcaCall) read() (int, bool) {
	t := c.term()
	if t == "" {
		return c.stale()
	}
	source := c.env("SKEIN_FAKE_ORCA_SOURCE")
	if source == "" {
		source = "screen"
	}
	b, err := os.ReadFile(filepath.Join(t, "typed")) //nolint:gosec // G304: a file of the stand-in's own folder
	if err != nil && !os.IsNotExist(err) {
		return failed(c.sys, err)
	}
	return c.answer(map[string]any{orcaTerminal: map[string]any{orcaHandle: filepath.Base(t),
		"source": source, "tail": strings.Split(strings.TrimRight(string(b), "\n"), "\n"), "truncated": false, "nextCursor": nil}})
}

func (c orcaCall) wait() (int, bool) {
	t := c.term()
	if t == "" {
		return c.stale()
	}
	code, err := strconv.Atoi(firstLine(filepath.Join(t, "dead")))
	if err != nil {
		return c.refuse("timeout", "fake orca: the terminal still runs")
	}
	return c.answer(map[string]any{"wait": map[string]any{orcaHandle: filepath.Base(t), "condition": "exit", "satisfied": true, "status": "exited", "exitCode": code}})
}

func (c orcaCall) close() (int, bool) {
	t := c.term()
	if t == "" {
		return c.stale()
	}
	if err := unplay(t, c.terms); err != nil {
		return failed(c.sys, err)
	}
	return c.answer(map[string]any{"close": map[string]any{orcaHandle: filepath.Base(t), "ptyKilled": true}})
}
