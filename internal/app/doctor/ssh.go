package doctor

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

const sshAnswered = "answered"

var errNoProbe = errors.New("no ssh was handed in to ask")

// An SSHProbe runs one command on an ssh host, read-only and in batch mode, holding ssh
// to the host keys already known: its stdout, the exit status of the command, or ssh's own
// 255 when it could not connect, and ssh's stderr. The wiring hands it in, so doctor runs
// no ssh itself (R8). An error is a call that did not run or did not answer.
type SSHProbe func(ctx context.Context, host string, remote ...string) (out string, status int, stderr string, err error)

// The names of an ssh host's checks, in the order doctor lists them.
const (
	SSHReachable = "reachable"
	SSHHostKey   = "host key"
)

// An SSHCheck is one thing doctor asked of an ssh host. Skipped is a check not made because
// an earlier one failed, Unread one whose answer could not be read (R9), neither a pass.
type SSHCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped,omitempty"`
	Unread  bool   `json:"unread,omitempty"`
	Detail  string `json:"detail"`
	Fix     string `json:"fix,omitempty"`
}

// An SSHHost is the ssh launcher's host with its checks.
type SSHHost struct {
	Host   string     `json:"host"`
	Checks []SSHCheck `json:"checks"`
}

// Failed is the checks that found a fault: neither passed, skipped nor unread.
func (h SSHHost) Failed() []SSHCheck {
	var out []SSHCheck
	for _, c := range h.Checks {
		if !c.OK && !c.Skipped && !c.Unread {
			out = append(out, c)
		}
	}
	return out
}

// SSH asks host whether ssh reaches it with a known host key and whether each program in needs is
// on its PATH, by three read-only commands, never accepting a key (the ssh launcher is
// opt-in, #4424). A fix names the host and the line a person runs; skein runs none of them.
// A nil probe reads nothing, so every check is unread.
func SSH(ctx context.Context, host string, probe SSHProbe, needs []string) SSHHost {
	h := SSHHost{Host: host}
	run := func(remote ...string) (string, int, string, error) {
		if probe == nil {
			return "", 0, "", errNoProbe
		}
		return probe(ctx, host, remote...)
	}
	_, status, stderr, err := run("true")
	switch {
	case err != nil:
		return h.unreadAll(needs, "the host could not be asked: "+err.Error())
	case status == 0:
		h.Checks = append(h.Checks,
			SSHCheck{Name: SSHReachable, OK: true, Detail: sshAnswered},
			SSHCheck{Name: SSHHostKey, OK: true, Detail: "known"})
	case strings.Contains(stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED") || strings.Contains(stderr, "has changed"):
		h.Checks = append(h.Checks,
			SSHCheck{Name: SSHReachable, OK: true, Detail: sshAnswered},
			SSHCheck{Name: SSHHostKey, Detail: host + "'s host key is not the one known_hosts holds", Fix: changedKeyFix(host)})
		return h.skipped("the host key is not trusted", needs...)
	case strings.Contains(stderr, "Host key verification failed") || strings.Contains(stderr, "host key is known"):
		h.Checks = append(h.Checks,
			SSHCheck{Name: SSHReachable, OK: true, Detail: sshAnswered},
			SSHCheck{Name: SSHHostKey, Detail: host + "'s host key is not in known_hosts", Fix: unknownKeyFix(host)})
		return h.skipped("the host key is not trusted", needs...)
	case status == 255:
		h.Checks = append(h.Checks, SSHCheck{Name: SSHReachable, Detail: host + " did not answer: " + firstLine(stderr),
			Fix: "run `ssh -o BatchMode=yes " + host + " true` and read why; check the name against ~/.ssh/config, the network and that sshd runs there"})
		return h.skipped("the host was not reached", append([]string{SSHHostKey}, needs...)...)
	default:
		return h.unreadAll(needs, "`true` exited "+strconv.Itoa(status)+": "+firstLine(stderr))
	}
	for _, prog := range needs {
		out, st, _, err := run("command", "-v", prog)
		switch {
		case err != nil:
			h.Checks = append(h.Checks, SSHCheck{Name: prog, Unread: true, Detail: "could not be read: " + err.Error()})
		case st == 0:
			h.Checks = append(h.Checks, SSHCheck{Name: prog, OK: true, Detail: strings.TrimSpace(out)})
		case st == 255:
			h.Checks = append(h.Checks, SSHCheck{Name: prog, Unread: true, Detail: "the connection dropped before it answered"})
		default:
			h.Checks = append(h.Checks, SSHCheck{Name: prog, Detail: prog + " is not on " + host + "'s PATH for a non-interactive login",
				Fix: "install " + prog + " on " + host + ", then run `ssh " + host + " command -v " + prog + "`: it must print a path"})
		}
	}
	return h
}

func unknownKeyFix(host string) string {
	return "run `ssh-keyscan -t ed25519 " + host + " | ssh-keygen -lf -` and check the fingerprint against the one on " + host +
		" (`ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` there); then run `ssh " + host + "` once yourself and answer yes. skein never adds a key"
}

func changedKeyFix(host string) string {
	return "find out why " + host + "'s key changed (a rebuilt host, or someone in between); only if it was rebuilt, run `ssh-keygen -R " +
		host + "`, then check the new fingerprint as for an unknown key: `ssh-keyscan -t ed25519 " + host + " | ssh-keygen -lf -`"
}

// skipped adds the named checks, not made for why.
func (h SSHHost) skipped(why string, names ...string) SSHHost {
	for _, n := range names {
		h.Checks = append(h.Checks, SSHCheck{Name: n, Skipped: true, Detail: "not checked: " + why})
	}
	return h
}

func (h SSHHost) unreadAll(needs []string, why string) SSHHost {
	for _, n := range append([]string{SSHReachable, SSHHostKey}, needs...) {
		h.Checks = append(h.Checks, SSHCheck{Name: n, Unread: true, Detail: why})
	}
	return h
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}
