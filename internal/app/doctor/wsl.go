package doctor

// What doctor says under WSL (D18): Windows runs agents
// through WSL, as Linux, but a folder off the distro's own disk, as on a Windows
// drive, has slow, unreliable locking, which the ledger, the spool and the index all take
// through flock, and no inotify; and with systemd off the Engine's user unit
// cannot be installed. Each is a finding that names its fix in the shell's
// own words. What holds each folder and whether systemd runs are handed in, read by the
// caller (the machine adapter says whether it is WSL at all): nothing here
// reads or writes a file. A systemd that could not be asked is unread, never
// "systemd is off" (R5).

import (
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A HeldFolder is a folder and what holds it.
type HeldFolder struct {
	Path string
	On   spec.VolumeReading
}

// WSLInput is what the WSL checks read: the state folder, each clone, and
// whether the distro's service manager, systemd, runs.
type WSLInput struct {
	State   HeldFolder
	Clones  []HeldFolder
	Manager spec.ManagerReading
}

// A WSLFinding is one thing WSL makes wrong, and its fix in the shell's
// words.
type WSLFinding struct {
	Text, Fix string
}

// WSL is doctor's findings for in, and what it could not read: one for the
// state folder or a clone off the distro's own disk, and one for systemd off, or on
// and not running for this account, which wsl.conf does not mend.
// A folder on that disk with systemd on finds nothing, and what was
// not read is unread, never a finding (R5).
func WSL(in WSLInput) (findings []WSLFinding, unread []string) {
	if off(in.State, "state folder", &unread) {
		findings = append(findings, WSLFinding{
			Text: "state folder is not on the distro's own disk but on " + in.State.On.Type + " (" + in.State.Path + "), such as a Windows drive or a network share: its locks are slow and unreliable, and it has no inotify",
			Fix:  `export XDG_STATE_HOME="$HOME/.local/state" in ~/.profile, with HOME under /home, and start skein again`,
		})
	}
	for _, c := range in.Clones {
		if off(c, "clone", &unread) {
			findings = append(findings, WSLFinding{
				Text: "clone is not on the distro's own disk but on " + c.On.Type + " (" + c.Path + "), such as a Windows drive or a network share: git and its locks run slow there, and file events do not arrive",
				Fix:  "git clone it again under ~ (cd ~ && git clone <its remote>) and point skein.toml at the new folder",
			})
		}
	}
	switch m := in.Manager; {
	case m.System == spec.Unread, m.System == spec.Yes && m.Account == spec.Unread:
		unread = append(unread, "whether systemd runs could not be read: "+m.Why) // Why says for whom
	case m.System == spec.No:
		findings = append(findings, WSLFinding{
			Text: "systemd is off: the Engine's user unit cannot be installed",
			Fix:  "add systemd=true under [boot] in /etc/wsl.conf, a file only root may edit, then run wsl.exe --shutdown in Windows and open the shell again",
		})
	case m.Account == spec.No:
		findings = append(findings, WSLFinding{
			Text: "this account has no systemd running, though the distro does: the Engine's user unit cannot be installed",
			Fix:  "open the distro's shell as this account, not through su or sudo (wsl.exe -u <account> in Windows), and run skein doctor again",
		})
	}
	return findings, unread
}

// off is whether f, what named, is on a file system that is none of the distro's
// own disk; one that was not read is added to unread and is not off.
func off(f HeldFolder, what string, unread *[]string) bool {
	if f.On.Local == spec.Unread {
		*unread = append(*unread, what+" "+f.Path+": what holds it was not read: "+f.On.Why)
	}
	return f.On.Local == spec.No
}
