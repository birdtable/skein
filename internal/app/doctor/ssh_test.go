package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// hostProbe answers as ssh does: stderr and a status for `true`, and a status per program for
// `command -v`. It records every command it was asked, so a test can hold doctor to read-only
// questions.
type hostProbe struct {
	trueStatus int
	trueStderr string
	missing    map[string]bool
	asked      *[]string
}

func (p hostProbe) probe(_ context.Context, host string, remote ...string) (string, int, string, error) {
	*p.asked = append(*p.asked, host+": "+strings.Join(remote, " "))
	if len(remote) == 1 && remote[0] == "true" {
		return "", p.trueStatus, p.trueStderr, nil
	}
	if len(remote) == 3 && remote[0] == "command" && remote[1] == "-v" {
		if p.missing[remote[2]] {
			return "", 1, "", nil
		}
		return "/usr/bin/" + remote[2] + "\n", 0, "", nil
	}
	return "", 0, "", errors.New("unexpected command " + strings.Join(remote, " "))
}

func needs() []string { return []string{"skein", "tmux"} }

func check(h SSHHost, name string) SSHCheck {
	for _, c := range h.Checks {
		if c.Name == name {
			return c
		}
	}
	return SSHCheck{Name: "missing " + name}
}

// Each ssh host is listed with whether it is reachable, whether its host key is known, and
// whether skein and tmux are found; each failure names the host and the line a person runs, an
// unknown key is never reported as fine, and doctor asks only `true` and `command -v`.
//
// What it costs when this fails: a person starts agents on a host whose key skein never
// checked, or finds out at the first start that skein or tmux is not there.
func TestDoctorChecksEachSSHHost(t *testing.T) {
	t.Parallel()
	const unknown = "No ED25519 host key is known for box and you have requested strict checking.\nHost key verification failed.\n"
	const changed = "@@@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @@@\nHost key verification failed.\n"
	cases := []struct {
		name  string
		p     hostProbe
		ok    []string
		bad   map[string]string // check -> text its fix holds
		skip  []string
		asked int
	}{
		{name: "all well", p: hostProbe{}, ok: []string{SSHReachable, SSHHostKey, "skein", "tmux"}, asked: 3},
		{name: "unknown key", p: hostProbe{trueStatus: 255, trueStderr: unknown},
			ok: []string{SSHReachable}, bad: map[string]string{SSHHostKey: "ssh-keyscan -t ed25519 box | ssh-keygen -lf -"},
			skip: []string{"skein", "tmux"}, asked: 1},
		{name: "changed key", p: hostProbe{trueStatus: 255, trueStderr: changed},
			ok: []string{SSHReachable}, bad: map[string]string{SSHHostKey: "ssh-keygen -R box"},
			skip: []string{"skein", "tmux"}, asked: 1},
		{name: "unreachable", p: hostProbe{trueStatus: 255, trueStderr: "ssh: connect to host box port 22: Connection timed out\n"},
			bad:  map[string]string{SSHReachable: "ssh -o BatchMode=yes box true"},
			skip: []string{SSHHostKey, "skein", "tmux"}, asked: 1},
		{name: "no tmux", p: hostProbe{missing: map[string]bool{"tmux": true}},
			ok: []string{SSHReachable, SSHHostKey, "skein"}, bad: map[string]string{"tmux": "install tmux on box"}, asked: 3},
		{name: "no skein", p: hostProbe{missing: map[string]bool{"skein": true}},
			ok: []string{SSHReachable, SSHHostKey, "tmux"}, bad: map[string]string{"skein": "install skein on box"}, asked: 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var asked []string
			c.p.asked = &asked
			h := SSH(t.Context(), "box", c.p.probe, needs())
			if h.Host != "box" {
				t.Errorf("host %q", h.Host)
			}
			for _, n := range c.ok {
				if got := check(h, n); !got.OK {
					t.Errorf("%s: %+v, want ok", n, got)
				}
			}
			for n, fix := range c.bad {
				got := check(h, n)
				if got.OK || got.Skipped || got.Unread || !strings.Contains(got.Fix, fix) || !strings.Contains(got.Fix+got.Detail, "box") {
					t.Errorf("%s: %+v, want a failure whose fix holds %q", n, got, fix)
				}
			}
			for _, n := range c.skip {
				if got := check(h, n); !got.Skipped || got.OK {
					t.Errorf("%s: %+v, want skipped", n, got)
				}
			}
			if len(h.Checks) != 4 {
				t.Errorf("%d checks, want 4", len(h.Checks))
			}
			if len(asked) != c.asked {
				t.Errorf("asked %v, want %d commands", asked, c.asked)
			}
			for _, a := range asked {
				if !strings.HasSuffix(a, ": true") && !strings.Contains(a, ": command -v ") {
					t.Errorf("%q is not a read-only question", a)
				}
			}
		})
	}
}

// A call that cannot run is unread on every check, never a pass; so is no probe at all.
//
// What it costs when this fails: a host doctor could not ask reads as healthy (R9).
func TestDoctorSSHUnreadIsNeverAPass(t *testing.T) {
	t.Parallel()
	fail := func(context.Context, string, ...string) (string, int, string, error) {
		return "", 0, "", errors.New("no ssh")
	}
	for name, p := range map[string]SSHProbe{"error": fail, "nil": nil} {
		h := SSH(t.Context(), "box", p, needs())
		if len(h.Checks) != 4 || len(h.Failed()) != 0 {
			t.Fatalf("%s: %+v", name, h)
		}
		for _, c := range h.Checks {
			if c.OK || !c.Unread {
				t.Errorf("%s: %+v, want unread", name, c)
			}
		}
	}
}
