package doctor

// What doctor says under WSL (D18): Windows runs agents
// through WSL, as Linux, but a folder on a Windows drive (/mnt/c) has slow,
// unreliable locking, which the ledger, the spool and the index all take
// through flock, and no inotify; and with systemd off the Engine's user unit
// cannot be installed. Each is a finding that names its fix in the shell's
// own words. The paths and /etc/wsl.conf's text are handed in, read by the
// caller (the machine adapter says whether it is WSL at all): nothing here
// reads or writes a file. A wsl.conf that could not be read is unread, never
// "systemd is off" (R5).

import (
	"path"
	"strings"
)

// WSLInput is what the WSL checks read: the state folder's path, each
// clone's, and /etc/wsl.conf's text, "" where there is none (systemd is off
// by default), or why it could not be read.
type WSLInput struct {
	State      string
	Clones     []string
	Conf       string
	ConfUnread string
}

// A WSLFinding is one thing WSL makes wrong, and its fix in the shell's
// words.
type WSLFinding struct {
	Text, Fix string
}

// defaultMountRoot is where WSL mounts the Windows drives when wsl.conf's
// [automount] root does not move them.
const defaultMountRoot = "/mnt/"

// WSL is doctor's findings for in, and what it could not read: one for the
// state folder or a clone on a Windows drive, and one for systemd off.
// A home path with systemd on finds nothing.
func WSL(in WSLInput) (findings []WSLFinding, unread []string) {
	conf := parseWSLConf(in.Conf)
	root := defaultMountRoot
	if r := conf["automount.root"]; r != "" {
		root = r
	}
	if onWindowsDrive(in.State, root) {
		findings = append(findings, WSLFinding{
			Text: "state folder is on a Windows drive (" + in.State + "): its locks are slow and unreliable, and it has no inotify",
			Fix:  `export XDG_STATE_HOME="$HOME/.local/state" in ~/.profile, with HOME under /home, and start skein again`,
		})
	}
	for _, c := range in.Clones {
		if onWindowsDrive(c, root) {
			findings = append(findings, WSLFinding{
				Text: "clone is on a Windows drive (" + c + "): git and its locks run slow there, and file events do not arrive",
				Fix:  "git clone it again under ~ (cd ~ && git clone <its remote>) and point skein.toml at the new folder",
			})
		}
	}
	if in.ConfUnread != "" {
		return findings, append(unread, "systemd: /etc/wsl.conf: "+in.ConfUnread)
	}
	if !strings.EqualFold(conf["boot.systemd"], "true") {
		findings = append(findings, WSLFinding{
			Text: "systemd is off: the Engine's user unit cannot be installed",
			Fix:  "add systemd=true under [boot] in /etc/wsl.conf, a file only root may edit, then run wsl.exe --shutdown in Windows and open the shell again",
		})
	}
	return findings, unread
}

// onWindowsDrive is whether p lies on a Windows drive mounted under root:
// the folder for one drive letter, such as /mnt/c, or anything inside it.
func onWindowsDrive(p, root string) bool {
	if p == "" || !strings.HasPrefix(p, "/") {
		return false
	}
	rest, ok := strings.CutPrefix(path.Clean(p)+"/", path.Clean(root)+"/")
	if !ok {
		return false
	}
	drive, _, _ := strings.Cut(rest, "/")
	return len(drive) == 1 && (drive[0] >= 'a' && drive[0] <= 'z' || drive[0] >= 'A' && drive[0] <= 'Z')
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
