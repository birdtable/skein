package doctor

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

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

// on, systemdOff, notMine, unasked and mineUnasked are what the service manager answers: it runs
// for this account, it is not the system's, it runs and not for this account, and
// either question could not be read.
var (
	on          = spec.ManagerReading{System: spec.Yes, Account: spec.Yes}
	systemdOff  = spec.ManagerReading{System: spec.No, Why: "no folder"}
	notMine     = spec.ManagerReading{System: spec.Yes, Account: spec.No, Why: "no socket"}
	unasked     = spec.ManagerReading{Why: "permission denied"}
	mineUnasked = spec.ManagerReading{System: spec.Yes, Why: "its socket is there"}
)

// TestWSL holds what decides each finding: what holds a folder and never its
// path, so a drive mounted anywhere is found and a disk mounted under /mnt is
// not; and what the service manager answers, never what wsl.conf says, since an edit
// of it changes nothing until WSL starts again. Each finding names its fix.
//
// What it costs when this fails: skein's locks sit on a drive that does not
// hold them and doctor says nothing, or it sends a person to move a folder that
// is where it belongs.
func TestWSL(t *testing.T) {
	t.Parallel()
	home := own("/home/someone/.local/state/skein")
	const state, systemd, account = "state folder is not on the distro's own disk but on 9p (", "systemd is off", "this account has no systemd running"
	cases := []struct {
		name string
		in   WSLInput
		want []string
	}{
		{"own disk, systemd on", WSLInput{State: home, Clones: []HeldFolder{own("/home/someone/acme")}, Manager: on}, nil},
		{"state on a drive", WSLInput{State: drive("/mnt/c/state"), Manager: on}, []string{state + "/mnt/c/state)"}},
		{"a drive mounted elsewhere", WSLInput{State: drive("/win/c/state"), Manager: on}, []string{state + "/win/c/state)"}},
		{"a disk mounted under /mnt", WSLInput{State: own("/mnt/d/state"), Manager: on}, nil},
		{"one clone on a drive", WSLInput{State: home, Clones: []HeldFolder{own("/home/someone/ok"), drive("/mnt/c/acme")}, Manager: on}, []string{"clone is not on the distro's own disk but on 9p (/mnt/c/acme)"}},
		{"systemd off", WSLInput{State: home, Manager: systemdOff}, []string{systemd}},
		{"systemd on, not for this account", WSLInput{State: home, Manager: notMine}, []string{account}},
		{"both", WSLInput{State: drive("/mnt/c/state"), Manager: systemdOff}, []string{state, systemd}},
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

// TestWSLUnreadIsNoFinding holds R5: a service manager that could not be
// asked is unread with why, never off, and a folder whose volume was not read is
// unread, never off the distro's disk; what was read still answers.
//
// What it costs when this fails: a person is told to edit a file as root, or to
// move their home, for a thing nobody read.
func TestWSLUnreadIsNoFinding(t *testing.T) {
	t.Parallel()
	for says, m := range map[string]spec.ManagerReading{
		"whether systemd runs could not be read: permission denied":   unasked,
		"whether systemd runs could not be read: its socket is there": mineUnasked,
	} {
		got, unread := WSL(WSLInput{State: drive("/mnt/c/state"), Clones: []HeldFolder{dim("/srv/acme")}, Manager: m})
		if want := []string{"clone /srv/acme: what holds it was not read: permission denied", says}; !slices.Equal(unread, want) {
			t.Errorf("unread %q, want %q", unread, want)
		}
		if len(got) != 1 || !strings.HasPrefix(got[0].Text, "state folder is not on") {
			t.Errorf("findings %q, want only the state folder's", texts(got))
		}
	}
}

// TestWSLFixesAreTheShells holds the words of each fix: it names what to type, and only a
// systemd that is off sends a person to wsl.conf.
func TestWSLFixesAreTheShells(t *testing.T) {
	t.Parallel()
	got, _ := WSL(WSLInput{State: drive("/mnt/c/state"), Clones: []HeldFolder{drive("/mnt/c/acme")}, Manager: systemdOff})
	if len(got) != 3 {
		t.Fatalf("findings %q, want three", texts(got))
	}
	for _, f := range got {
		if !strings.Contains(f.Fix, "export ") && !strings.Contains(f.Fix, "git clone") && !strings.Contains(f.Fix, "wsl.exe --shutdown") {
			t.Errorf("fix %q names no command", f.Fix)
		}
	}
	mine, _ := WSL(WSLInput{State: own("/home/someone"), Manager: notMine})
	if len(mine) != 1 || !strings.Contains(mine[0].Fix, "wsl.exe -u") || strings.Contains(mine[0].Fix, "wsl.conf") {
		t.Errorf("systemd on and not for this account: %+v, want the account's own shell and nothing of wsl.conf", mine)
	}
}
