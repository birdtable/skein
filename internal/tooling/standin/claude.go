package standin

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// claude stands in for Claude Code. It reads nothing of the machine's: it
// prints the fixture in the config home it is given, hosts background
// sessions there as claude --bg does (background.go), and refuses every call
// but the two skein makes to read and the two its claude launcher makes to
// start and stop a session.
//
//	CLAUDE_CONFIG_DIR, else $HOME/.claude   the home, as claude reads it
//	<home>/fake-agents.json                 what agents --json prints ([] without it)
//	<home>/fake-mode, else FAKE_CLAUDE_MODE slow, late, garbage, fail, huge or left
//	                                        (left: a hold left behind holds stdout;
//	                                        late: slow's sleep, then the fixture)
//	FAKE_CLAUDE_SLEEP                       how long slow and late sleep (30 s)
//	FAKE_CLAUDE_VERSION                     what --version prints (2.1.304)
//	FAKE_CLAUDE_LOG                         a file each call appends its home to
func claude(s sys, args []string) (int, bool) {
	dir := s.env("CLAUDE_CONFIG_DIR")
	home := dir
	if home == "" {
		home = filepath.Join(s.env("HOME"), ".claude")
	}
	mode := s.env("FAKE_CLAUDE_MODE")
	if b, err := os.ReadFile(filepath.Join(home, "fake-mode")); err == nil { //nolint:gosec // G304: the test's own fixture
		mode = strings.TrimRight(string(b), "\n")
	}
	line := strings.Join(args, " ")
	if log := s.env("FAKE_CLAUDE_LOG"); log != "" {
		named := dir
		if named == "" {
			named = "default"
		}
		if err := appendLine(log, named+" "+line); err != nil {
			return failed(s, err)
		}
	}
	switch {
	case line == "--version":
		v := s.env("FAKE_CLAUDE_VERSION")
		if v == "" {
			v = "2.1.304"
		}
		return say(s.out, 0, "%s (Claude Code)", v)
	case len(args) > 0 && args[0] == "--bg":
		return bgStart(s, home, mode, args[1:])
	case len(args) == 2 && args[0] == "stop":
		return bgStop(s, home, args[1])
	case line == "agents --json", line == "agents --json --all",
		strings.HasPrefix(line, "agents --json --cwd "), strings.HasPrefix(line, "agents --json --all --cwd "):
	default:
		return say(s.errOut, 64, "the fake claude refuses: %s", line)
	}
	switch mode {
	case "slow", "late":
		secs, err := strconv.Atoi(s.env("FAKE_CLAUDE_SLEEP"))
		if err != nil {
			secs = 30
		}
		time.Sleep(time.Duration(secs) * time.Second)
		if mode == "slow" {
			return 0, true
		}
	case "garbage":
		return say(s.out, 0, `{"sessionId": "not an array`)
	case "fail":
		return say(s.errOut, 1, "fake failure")
	case "left":
		if err := leave(s, 30); err != nil {
			return failed(s, err)
		}
	case "huge":
		_, _ = s.out.Write([]byte(strings.Repeat(" ", 9000000))) //nolint:errcheck // a reader that stops early is what huge is for
		return 0, true
	}
	b, err := os.ReadFile(filepath.Join(home, "fake-agents.json")) //nolint:gosec // G304: the test's own fixture
	if err != nil {
		b = []byte("[]\n")
	}
	cwd := ""
	if i := slices.Index(args, "--cwd"); i >= 0 && i+1 < len(args) {
		cwd = args[i+1]
	}
	bg, err := bgListed(home, slices.Contains(args, "--all"), cwd)
	if err != nil {
		return failed(s, err)
	}
	if len(bg) > 0 {
		// a home with no background session prints its fixture as it is
		// written, whatever it holds
		if b, err = bgMerged(b, bg); err != nil {
			return failed(s, err)
		}
	}
	_, _ = s.out.Write(b) //nolint:errcheck // a reader that stops early is its own test
	return 0, true
}
