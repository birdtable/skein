package doctor

// What doctor says under WSL (D18): Windows runs agents
// through WSL, as Linux, but a folder off the distro's own disk, as on a Windows
// drive, has slow, unreliable locking, which the ledger, the spool and the index all take
// through flock, and no inotify; and with systemd off the Engine's user unit
// cannot be installed. Each is a finding that names its fix in the shell's
// own words. What holds each folder and /etc/wsl.conf's text are handed in, read by the
// caller (the machine adapter says whether it is WSL at all): nothing here
// reads or writes a file. A wsl.conf that could not be read is unread, never
// "systemd is off" (R5).

import (
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A HeldFolder is a folder and what holds it.
type HeldFolder struct {
	Path string
	On   spec.VolumeReading
}

// WSLInput is what the WSL checks read: the state folder, each clone, and
// /etc/wsl.conf's text, "" where there is none (systemd is off by default), or
// why it could not be read.
type WSLInput struct {
	State      HeldFolder
	Clones     []HeldFolder
	Conf       string
	ConfUnread string
}

// A WSLFinding is one thing WSL makes wrong, and its fix in the shell's
// words.
type WSLFinding struct {
	Text, Fix string
}

// WSL is doctor's findings for in, and what it could not read: one for the
// state folder or a clone off the distro's own disk, and one for systemd off.
// A folder on that disk with systemd on finds nothing, and one whose volume was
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
	if in.ConfUnread != "" {
		return findings, append(unread, "systemd: /etc/wsl.conf: "+in.ConfUnread)
	}
	if !strings.EqualFold(parseWSLConf(in.Conf)["boot.systemd"], "true") {
		findings = append(findings, WSLFinding{
			Text: "systemd is off: the Engine's user unit cannot be installed",
			Fix:  "add systemd=true under [boot] in /etc/wsl.conf, a file only root may edit, then run wsl.exe --shutdown in Windows and open the shell again",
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

// parseWSLConf reads wsl.conf's text as WSL does, an INI file: each
// "key = value" under its [section], as "section.key", lower-cased, with
// the value's quotes and a trailing comment taken off. A later key wins.
func parseWSLConf(text string) map[string]string {
	out := map[string]string{}
	section := ""
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if end := strings.Index(line, "]"); end > 0 {
				section = strings.ToLower(strings.TrimSpace(line[1:end]))
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if i := strings.IndexAny(value, "#;"); i >= 0 {
			value = value[:i]
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		out[section+"."+strings.ToLower(strings.TrimSpace(key))] = value
	}
	return out
}
