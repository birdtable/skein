package doctor

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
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

// own, drive and dim are a folder on the distro's own disk, one on a Windows
// drive as WSL 2 mounts it, and one whose volume was not read.
func own(p string) HeldFolder {
	return HeldFolder{p, spec.VolumeReading{Local: spec.Yes, Type: "ext4"}}
}

func drive(p string) HeldFolder {
	return HeldFolder{p, spec.VolumeReading{Local: spec.No, Type: "9p"}}
}

func dim(p string) HeldFolder {
	return HeldFolder{p, spec.VolumeReading{Local: spec.Unread, Why: "permission denied"}}
}

// TestWSL holds what decides each finding: what holds a folder and never its
// path, so a drive mounted anywhere is found and a disk mounted under /mnt is
// not; and a wsl.conf without boot.systemd has systemd off. Each finding names
// its fix.
//
// What it costs when this fails: skein's locks sit on a drive that does not
// hold them and doctor says nothing, or it sends a person to move a folder that
// is where it belongs.
func TestWSL(t *testing.T) {
	t.Parallel()
	conf := shipped(t)
	home := own("/home/someone/.local/state/skein")
	const state, systemd = "state folder is not on the distro's own disk but on 9p (", "systemd is off"
	cases := []struct {
		name string
		in   WSLInput
		want []string
	}{
		{"own disk, systemd on", WSLInput{State: home, Clones: []HeldFolder{own("/home/someone/acme")}, Conf: conf}, nil},
		{"state on a drive", WSLInput{State: drive("/mnt/c/state"), Conf: conf}, []string{state + "/mnt/c/state)"}},
		{"a drive mounted elsewhere", WSLInput{State: drive("/win/c/state"), Conf: conf}, []string{state + "/win/c/state)"}},
		{"a disk mounted under /mnt", WSLInput{State: own("/mnt/d/state"), Conf: conf}, nil},
		{"one clone on a drive", WSLInput{State: home, Clones: []HeldFolder{own("/home/someone/ok"), drive("/mnt/c/acme")}, Conf: conf}, []string{"clone is not on the distro's own disk but on 9p (/mnt/c/acme)"}},
		{"no wsl.conf", WSLInput{State: home}, []string{systemd}},
		{"boot without systemd", WSLInput{State: home, Conf: "[boot]\ncommand = echo\n"}, []string{systemd}},
		{"systemd false", WSLInput{State: home, Conf: "[boot]\nsystemd = false\n"}, []string{systemd}},
		{"systemd under another section", WSLInput{State: home, Conf: "[user]\nsystemd=true\n"}, []string{systemd}},
		{"systemd in quotes", WSLInput{State: home, Conf: "[boot]\nsystemd = \"TRUE\" # on\n"}, nil},
		{"both", WSLInput{State: drive("/mnt/c/state")}, []string{state, systemd}},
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

// TestWSLUnreadIsNoFinding holds R5: a wsl.conf that could not be read is
// unread, never "systemd is off", and a folder whose volume was not read is
// unread, never off the distro's disk; what was read still answers.
//
// What it costs when this fails: a person is told to edit a file as root, or to
// move their home, for a thing nobody read.
func TestWSLUnreadIsNoFinding(t *testing.T) {
	t.Parallel()
	got, unread := WSL(WSLInput{State: drive("/mnt/c/state"), Clones: []HeldFolder{dim("/srv/acme")}, ConfUnread: "permission denied"})
	if want := []string{"clone /srv/acme: what holds it was not read: permission denied", "systemd: /etc/wsl.conf: permission denied"}; !slices.Equal(unread, want) {
		t.Errorf("unread %q, want %q", unread, want)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0].Text, "state folder is not on") {
		t.Errorf("findings %q, want only the state folder's", texts(got))
	}
}

// TestWSLFixesAreTheShells holds D18's words: each fix names what to type.
func TestWSLFixesAreTheShells(t *testing.T) {
	t.Parallel()
	got, _ := WSL(WSLInput{State: drive("/mnt/c/state"), Clones: []HeldFolder{drive("/mnt/c/acme")}})
	if len(got) != 3 {
		t.Fatalf("findings %q, want three", texts(got))
	}
	for _, f := range got {
		if !strings.Contains(f.Fix, "export ") && !strings.Contains(f.Fix, "git clone") && !strings.Contains(f.Fix, "wsl.exe --shutdown") {
			t.Errorf("fix %q names no command", f.Fix)
		}
	}
}
