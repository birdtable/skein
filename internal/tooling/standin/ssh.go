package standin

import (
	"os"
	"path/filepath"
	"strings"
)

// ssh stands in for ssh. It connects to nothing and runs no program: it logs
// the call and answers as a host that is up.
//
//	SKEIN_FAKE_SSH_DIR    calls.log, every call's arguments, a line each
//	SKEIN_FAKE_SSH_FAIL   a word: any call naming it exits 255, as ssh does
//	                      when it cannot connect
//
// A call is ssh's options, "--", the host and the remote command; it prints
// the host and the command on one line. A call with no host exits 255.
func ssh(s sys, args []string) (int, bool) {
	d := s.env("SKEIN_FAKE_SSH_DIR")
	if d == "" {
		return say(s.errOut, 2, "the fake ssh needs SKEIN_FAKE_SSH_DIR")
	}
	if err := os.MkdirAll(d, 0o750); err != nil {
		return failed(s, err)
	}
	line := join(args)
	if err := appendLine(filepath.Join(d, "calls.log"), line); err != nil {
		return failed(s, err)
	}
	if w := s.env("SKEIN_FAKE_SSH_FAIL"); w != "" && strings.Contains(line, w) {
		return say(s.errOut, 255, "ssh: connect to host %s: Connection refused", w)
	}
	rest := args
	for i, a := range args {
		if a == "--" {
			rest = args[i+1:]
			break
		}
	}
	if len(rest) == 0 {
		return say(s.errOut, 255, "usage: ssh [options] host [command]")
	}
	return say(s.out, 0, "fake ssh: %s", join(rest))
}
