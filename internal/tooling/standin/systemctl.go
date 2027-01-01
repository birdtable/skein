package standin

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// systemctl stands in for systemctl --user. It runs no program: each unit it
// holds is a file under $SKEIN_FAKE_SYSTEMCTL_DIR/units, named by the unit,
// holding its enablement, its active state and a pid; a unit loads while its
// file is in the user's systemd folder (XDG_CONFIG_HOME or ~/.config,
// /systemd/user), as go-proc/service writes it.
//
//	SKEIN_FAKE_SYSTEMCTL_DIR     the units, and calls.log, every call
//	--user daemon-reload         forgets a unit whose file is gone
//	--user enable --now <u>      enabled, active, pid 4242; 1 with no file
//	--user enable <u>            enabled, and as active as it was; 1 with no file
//	--user disable <u>           disabled
//	--user stop <u>              inactive, no pid; 1 for a unit it does not hold
//	--user start|restart <u>     active, a new pid; 5 when not loaded
//	--user show -p <props> <u>   each prop as Name=value
//	SKEIN_FAKE_SYSTEMCTL_FAULT   set: every call fails as with no user
//	                             session ("Failed to connect to bus")
func systemctl(s sys, args []string) (int, bool) {
	d := s.env("SKEIN_FAKE_SYSTEMCTL_DIR")
	if d == "" {
		return say(s.errOut, 1, "the fake systemctl needs SKEIN_FAKE_SYSTEMCTL_DIR")
	}
	units := filepath.Join(d, "units")
	if err := os.MkdirAll(units, 0o755); err != nil { //nolint:gosec // G301: the test's own folder
		return failed(s, err)
	}
	if err := appendLine(filepath.Join(d, "calls.log"), join(args)); err != nil {
		return failed(s, err)
	}
	if s.env("SKEIN_FAKE_SYSTEMCTL_FAULT") != "" {
		return say(s.errOut, 1, "Failed to connect to bus: No medium found")
	}
	if len(args) == 0 || args[0] != "--user" {
		return say(s.errOut, 64, "fake systemctl: --user only: %s", join(args))
	}
	config := s.env("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(s.env("HOME"), ".config")
	}
	c := unitCall{sys: s, units: units, folder: filepath.Join(config, "systemd", "user"), args: args[1:]}
	switch c.arg(0) {
	case "daemon-reload":
		return c.reload()
	case "enable":
		return c.enable()
	case "disable":
		u := c.read(c.arg(1))
		return c.written(c.arg(1), unit{"disabled", u.active, u.pid})
	case "stop":
		u := c.read(c.arg(1))
		if !isFile(filepath.Join(c.units, c.arg(1))) {
			return 1, true
		}
		return c.written(c.arg(1), unit{u.enabled, "inactive", 0})
	case "start", "restart":
		if !isFile(filepath.Join(c.folder, c.arg(1))) {
			return say(s.errOut, 5, "Failed to %s %s: Unit %s not found.", c.arg(0), c.arg(1), c.arg(1))
		}
		u := c.read(c.arg(1))
		return c.written(c.arg(1), unit{u.enabled, unitActive, u.pid + 1})
	case "show":
		return c.show()
	}
	return say(s.errOut, 64, "fake systemctl: no such call: %s", join(c.args))
}

// unitCall is one systemctl --user call: its process, the stand-in's units,
// the user's systemd folder and the arguments after --user.
type unitCall struct {
	sys
	units  string
	folder string
	args   []string
}

// unitActive is a running unit's active state, as systemctl prints it.
const unitActive = "active"

// unit is one unit's file: its enablement, its active state and its pid.
type unit struct {
	enabled string
	active  string
	pid     int
}

// arg is the call's i'th argument, "" past its end.
func (c unitCall) arg(i int) string {
	if i < len(c.args) {
		return c.args[i]
	}
	return ""
}

// read is the unit the stand-in holds under name, and one disabled, inactive
// and with no pid where it holds none.
func (c unitCall) read(name string) unit {
	u := unit{"disabled", "inactive", 0}
	b, err := os.ReadFile(filepath.Join(c.units, name)) //nolint:gosec // G304: a unit this stand-in wrote
	if err != nil || name == "" {
		return u
	}
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	u = unit{}
	if len(f) > 0 {
		u.enabled = f[0]
	}
	if len(f) > 1 {
		u.active = f[1]
	}
	if len(f) > 2 {
		u.pid, _ = strconv.Atoi(f[2]) //nolint:errcheck // a pid it cannot read is none
	}
	return u
}

// written writes the unit under name and ends the call: 0, or the stand-in's
// own failure.
func (c unitCall) written(name string, u unit) (int, bool) {
	body := fmt.Sprintf("%s %s %d\n", u.enabled, u.active, u.pid)
	if err := os.WriteFile(filepath.Join(c.units, name), []byte(body), 0o644); err != nil { //nolint:gosec // G306: the test's own folder
		return failed(c.sys, err)
	}
	return 0, true
}

func (c unitCall) reload() (int, bool) {
	held, err := os.ReadDir(c.units)
	if err != nil {
		return failed(c.sys, err)
	}
	for _, e := range held {
		if !isFile(filepath.Join(c.units, e.Name())) || isFile(filepath.Join(c.folder, e.Name())) {
			continue
		}
		if err := os.Remove(filepath.Join(c.units, e.Name())); err != nil {
			return failed(c.sys, err)
		}
	}
	return 0, true
}

func (c unitCall) enable() (int, bool) {
	name, now := c.arg(1), c.arg(1) == "--now"
	if now {
		name = c.arg(2)
	}
	if !isFile(filepath.Join(c.folder, name)) {
		return say(c.errOut, 1, "Failed to enable unit: Unit file %s does not exist.", name)
	}
	if now {
		return c.written(name, unit{"enabled", unitActive, 4242})
	}
	u := c.read(name)
	return c.written(name, unit{"enabled", u.active, u.pid})
}

func (c unitCall) show() (int, bool) {
	if c.arg(1) != "-p" {
		return say(c.errOut, 64, "fake systemctl: show -p only")
	}
	name := c.arg(3)
	if name == "" && c.arg(2) == "Version" { // the manager's own, which go-proc asks to see whether it answers
		return say(c.out, 0, "Version=257")
	}
	u := c.read(name)
	props := map[string]string{
		"LoadState": "not-found", "UnitFileState": "", "ActiveState": u.active, "SubState": "dead",
		"Result": "success", "MainPID": strconv.Itoa(u.pid), "FragmentPath": "",
		"NeedDaemonReload": "no", // it keeps no copy of a unit's file
	}
	if file := filepath.Join(c.folder, name); isFile(file) {
		props["LoadState"], props["UnitFileState"], props["FragmentPath"] = "loaded", u.enabled, file
	}
	if u.active == unitActive {
		props["SubState"] = "running"
	}
	for _, p := range strings.FieldsFunc(c.arg(2), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if v, ok := props[p]; ok {
			_, _ = fmt.Fprintf(c.out, "%s=%s\n", p, v) //nolint:errcheck // a reader that stops early is its own test
		}
	}
	return 0, true
}

// isFile is whether path is a file, a link to one followed.
func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}
