package standin

import (
	_ "embed"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// codexThread is the thread a line of a recorded run names.
var codexThread = regexp.MustCompile(`"thread_id":"[^"]*"`)

// codexRun is the recorded run codex prints where the test names none: the
// codex runtime's own testdata/stream.jsonl, held equal to it by
// TestTheCodexStandInPrintsTheRecordedRunWhereNoneIsNamed.
//
//go:embed testdata/codex-stream.jsonl
var codexRun []byte

// codex stands in for the Codex CLI. It starts nothing and reads nothing of
// the machine's: it prints the version, the login status and a recorded
// headless run, and refuses every other call with 64.
//
//	CODEX_HOME, else $HOME/.codex  the home, as codex reads it
//	<home>/fake-login, else FAKE_CODEX_LOGIN  chatgpt, apikey or none (chatgpt)
//	FAKE_CODEX_VERSION             what --version prints (0.46.0)
//	FAKE_CODEX_STREAM              the run's JSON lines, a file (codexRun)
//	FAKE_CODEX_LOG                 a file each call appends its home and words to
//
// A run is `exec --json <prompt>`; a resume is `exec --json resume <id>
// <prompt>`, whose stream names <id> as its thread.
func codex(s sys, args []string) (int, bool) {
	home := s.env("CODEX_HOME")
	if home == "" {
		home = filepath.Join(s.env("HOME"), ".codex")
	}
	login := s.env("FAKE_CODEX_LOGIN")
	if login == "" {
		login = "chatgpt"
	}
	if b, err := os.ReadFile(filepath.Join(home, "fake-login")); err == nil { //nolint:gosec // G304: the test's own home
		login = strings.TrimRight(string(b), "\n")
	}
	words := join(args)
	if log := s.env("FAKE_CODEX_LOG"); log != "" {
		named := s.env("CODEX_HOME")
		if named == "" {
			named = "default"
		}
		if err := appendLine(log, named+" "+words); err != nil {
			return failed(s, err)
		}
	}
	const run, resume = "exec --json ", "exec --json resume "
	switch {
	case words == "--version":
		version := s.env("FAKE_CODEX_VERSION")
		if version == "" {
			version = "0.46.0"
		}
		return say(s.out, 0, "codex-cli %s", version)
	case words == "login status":
		switch login {
		case "chatgpt":
			return say(s.out, 0, "Logged in using ChatGPT")
		case "apikey":
			return say(s.out, 0, "Logged in using an API key")
		}
		return say(s.out, 1, "Not logged in")
	case strings.HasPrefix(words, resume) && strings.Index(words[len(resume):], " ") > 0:
		id := ""
		if len(args) > 3 {
			id = args[3]
		}
		return codexStream(s, func(line string) string {
			if at := codexThread.FindStringIndex(line); at != nil {
				return line[:at[0]] + `"thread_id":` + jsonString(id) + line[at[1]:]
			}
			return line
		})
	case len(words) > len(run) && strings.HasPrefix(words, run):
		return codexStream(s, func(line string) string { return line })
	}
	return say(s.errOut, 64, "the fake codex refuses: %s", words)
}

// codexStream prints the recorded run, each line as each gives it, and ends
// 0 whether or not the recording could be read, as the script's cat did.
func codexStream(s sys, each func(string) string) (int, bool) {
	b := codexRun
	if named := s.env("FAKE_CODEX_STREAM"); named != "" {
		var err error
		if b, err = os.ReadFile(named); err != nil { //nolint:gosec // G304: the file the test names
			return say(s.errOut, 0, "the fake codex has no recorded run: %v", err)
		}
	}
	lines := strings.SplitAfter(string(b), "\n")
	for i, l := range lines {
		lines[i] = each(l)
	}
	_, _ = s.out.Write([]byte(strings.Join(lines, ""))) //nolint:errcheck // a reader that stops early is its own test
	return 0, true
}
