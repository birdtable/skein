package doctor

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// shipped is testdata/wsl.conf, a distribution's wsl.conf with systemd on.
func shipped(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/wsl.conf")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// texts is each finding's text.
func texts(fs []WSLFinding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Text)
	}
	return out
}

// TestWSL holds the three answers the ticket names: a state folder
// on /mnt/c is on a Windows drive, a wsl.conf without boot.systemd has
// systemd off, and a home path with systemd on finds nothing. Each finding
// names its fix.
func TestWSL(t *testing.T) {
	t.Parallel()
	conf := shipped(t)
	cases := []struct {
		name string
		in   WSLInput
		want []string
	}{
		{"home path, systemd on", WSLInput{State: "/home/someone/.local/state/skein", Clones: []string{"/home/someone/acme"}, Conf: conf}, nil},
		{"state on /mnt/c", WSLInput{State: "/mnt/c/Users/someone/state/skein", Conf: conf}, []string{"state folder is on a Windows drive"}},
		{"state is the drive itself", WSLInput{State: "/mnt/d", Conf: conf}, []string{"state folder is on a Windows drive"}},
		{"clone on /mnt/c", WSLInput{State: "/home/someone/.local/state/skein", Clones: []string{"/home/someone/ok", "/mnt/c/src/acme"}, Conf: conf}, []string{"clone is on a Windows drive (/mnt/c/src/acme)"}},
		{"no wsl.conf", WSLInput{State: "/home/someone/.local/state/skein"}, []string{"systemd is off"}},
		{"boot without systemd", WSLInput{State: "/home/someone/.local/state/skein", Conf: "[boot]\ncommand = echo\n"}, []string{"systemd is off"}},
		{"systemd false", WSLInput{State: "/home/someone/.local/state/skein", Conf: "[boot]\nsystemd = false\n"}, []string{"systemd is off"}},
		{"systemd under another section", WSLInput{State: "/home/someone/.local/state/skein", Conf: "[user]\nsystemd=true\n"}, []string{"systemd is off"}},
		{"both", WSLInput{State: "/mnt/c/state"}, []string{"state folder is on a Windows drive", "systemd is off"}},
		{"WSL's own mounts are not drives", WSLInput{State: "/mnt/wsl/state", Clones: []string{"/mnt/wslg/x", "/mntc/x", "relative/mnt/c"}, Conf: conf}, nil},
		{"automount root moved", WSLInput{State: "/win/c/state", Clones: []string{"/mnt/c/acme"}, Conf: "[automount]\nroot = /win/ # moved\n[boot]\nsystemd = \"TRUE\"\n"}, []string{"state folder is on a Windows drive"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, unread := WSL(c.in)
			if len(unread) != 0 {
				t.Fatalf("unread %q, want none", unread)
			}
			if len(got) != len(c.want) {
				t.Fatalf("findings %q, want %q", texts(got), c.want)
			}
			for i, f := range got {
				if !strings.HasPrefix(f.Text, c.want[i]) {
					t.Errorf("finding %d is %q, want it to open %q", i, f.Text, c.want[i])
				}
				if f.Fix == "" {
					t.Errorf("finding %q names no fix (D18)", f.Text)
				}
			}
		})
	}
}

// TestWSLUnreadConfIsNotSystemdOff holds R5: a wsl.conf that could not be
// read is unread, never "systemd is off", and the path checks still answer.
func TestWSLUnreadConfIsNotSystemdOff(t *testing.T) {
	t.Parallel()
	got, unread := WSL(WSLInput{State: "/mnt/c/state", ConfUnread: "permission denied"})
	if want := []string{"systemd: /etc/wsl.conf: permission denied"}; !slices.Equal(unread, want) {
		t.Errorf("unread %q, want %q", unread, want)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0].Text, "state folder is on a Windows drive") {
		t.Errorf("findings %q, want only the state folder's", texts(got))
	}
}

// TestWSLFixesAreTheShells holds D18's words: each fix names what to type.
func TestWSLFixesAreTheShells(t *testing.T) {
	t.Parallel()
	got, _ := WSL(WSLInput{State: "/mnt/c/state", Clones: []string{"/mnt/c/acme"}})
	for _, f := range got {
		if !strings.Contains(f.Fix, "export ") && !strings.Contains(f.Fix, "git clone") && !strings.Contains(f.Fix, "wsl.exe --shutdown") {
			t.Errorf("fix %q names no command", f.Fix)
		}
	}
}
