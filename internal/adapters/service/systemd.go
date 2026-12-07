package service

// The unit half of the Service on Linux: the systemd user unit that runs
// the Engine, which go-proc/service writes to the user's systemd folder and
// has systemctl --user enable and start.

import (
	"bufio"
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// unitMarker is the line every unit skein writes starts with: skein edits
// and removes no unit file of its names without it, or without
// watchMarker, the line a project's own watch unit from before the Engine
// starts with.
const (
	unitMarker  = "# Written by skein: skein edits and removes no unit without this line."
	watchMarker = "# Written by skein for a project's watch: skein edits and removes no unit without this line."
)

// systemdRestartSec is how many seconds systemd waits before it runs a
// unit that died again, as the plist's ThrottleInterval.
const systemdRestartSec = "60"

// systemdUnit is a's systemd user unit: skein with a.Args, the Engine, at
// login, and again whenever it exits non-zero or dies (Restart=on-failure),
// its output appended to a.Log. The Engine exits 0 only when stopped on
// purpose, so a stopped one stays stopped; with nil Args it is a project's
// watch, as units were before the Engine, and empty Args run the program
// with none.
// a.Restart turns the start again off, or sets its pause.
// A user unit keeps running after logout only with lingering, which is the
// person's to turn on: skein says the step and never runs it.
func systemdUnit(a spec.ServiceUnit) []byte {
	q := func(s string) string { return gp.Quote("linux", s) }
	// a path setting takes its value as written, with no quoting, but for
	// its % specifiers
	raw := func(s string) string { return strings.ReplaceAll(s, "%", "%%") }
	var b bytes.Buffer
	b.WriteString(unitMarker + "\n")
	fmt.Fprintf(&b, "[Unit]\nDescription=skein, %s\n\n[Service]\nType=simple\n", raw(a.Label))
	fmt.Fprintf(&b, "WorkingDirectory=%s\n", raw(a.Dir))
	args, rest := []string{q(a.Skein)}, a.Args
	if rest == nil {
		rest = watchArgs(a)
	}
	for _, s := range rest {
		args = append(args, q(s))
	}
	fmt.Fprintf(&b, "ExecStart=%s\n", strings.Join(args, " "))
	keys := make([]string, 0, len(a.Env))
	for k := range a.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		// an Environment= value takes % as a specifier and no $ (go-proc's own rule)
		fmt.Fprintf(&b, "Environment=%s\n", strings.ReplaceAll(q(k+"="+a.Env[k]), "$$", "$"))
	}
	fmt.Fprintf(&b, "StandardOutput=append:%s\nStandardError=append:%s\n", raw(a.Log), raw(a.Log))
	restart := "Restart=on-failure\nRestartSec=" + pauseSeconds(a, systemdRestartSec)
	if a.Restart.Off {
		restart = "Restart=no"
	}
	b.WriteString(restart + "\n\n[Install]\nWantedBy=default.target\n")
	return b.Bytes()
}

// pauseSeconds is a's own pause in whole seconds, or def where it has none.
func pauseSeconds(a spec.ServiceUnit, def string) string {
	if a.Restart.Pause <= 0 {
		return def
	}
	return strconv.Itoa(int(a.Restart.Pause / time.Second))
}

// systemdProgram is the program the unit body runs: the first word of its
// ExecStart, unquoted.
func systemdProgram(body []byte) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(body))
	for sc.Scan() {
		v, ok := strings.CutPrefix(sc.Text(), "ExecStart=")
		if !ok {
			continue
		}
		if strings.HasPrefix(v, `"`) {
			end := strings.Index(v[1:], `"`)
			if end < 0 {
				return "", fmt.Errorf("its ExecStart's program has no closing quote")
			}
			return strings.NewReplacer(`\\`, `\`, `\"`, `"`, "%%", "%", "$$", "$").Replace(v[1 : end+1]), nil
		}
		prog, _, _ := strings.Cut(v, " ")
		return strings.NewReplacer("%%", "%", "$$", "$").Replace(prog), nil
	}
	return "", fmt.Errorf("it has no ExecStart")
}

// watchArgs is what the unit runs skein with for a's watch: up --apply
// --watch in the foreground on the roster's file, and, with a.WatchLog,
// --log naming the file the watch writes its own lines to, so the unit's
// output holds only what the process says outside them, as a crash trace.
func watchArgs(a spec.ServiceUnit) []string {
	args := []string{"up", "--apply", "--watch", "--foreground", "--file", a.File}
	if a.WatchLog != "" {
		args = append(args, "--log", a.WatchLog)
	}
	return args
}

// written is whether body is a unit skein wrote: its first line is the
// marker, or a project's watch unit's from before the Engine.
func written(body []byte) bool {
	first, _, _ := bytes.Cut(body, []byte("\n"))
	return string(first) == unitMarker || string(first) == watchMarker
}
