package service

// The unit half of the Service on macOS: the plist launchd loads, what it
// runs, and the PATH it runs with. go-proc/service writes it.

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// launchdThrottle is how many seconds launchd waits before it runs a unit
// that died again, so one that cannot start retries once a minute.
const launchdThrottle = "60"

// plistProgram is the program the launchd agent at path runs: the first of
// its ProgramArguments, as plist writes it.
func plistProgram(path string) (string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the person's own LaunchAgents
	if err != nil {
		return "", err
	}
	_, after, ok := strings.Cut(string(b), "<key>ProgramArguments</key>")
	if !ok {
		return "", fmt.Errorf("%s has no ProgramArguments", path)
	}
	_, after, ok = strings.Cut(after, "<string>")
	inner, _, closed := strings.Cut(after, "</string>")
	if !ok || !closed {
		return "", fmt.Errorf("%s has no program in its ProgramArguments", path)
	}
	var v string
	if err := xml.Unmarshal([]byte("<s>"+inner+"</s>"), &v); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return v, nil
}

// plist is a's plist, the launchd agent that brings the Engine back after a
// reboot and keeps it running: skein with a.Args at login, and again
// whenever it exits non-zero or dies. The Engine exits 0 only when it is
// stopped on purpose (^C, or launchctl's SIGTERM), so KeepAlive's
// SuccessfulExit=false leaves a stopped Engine stopped. With nil Args it is
// a project's watch, as units were before the Engine; empty Args run the
// program with none.
//
// With a.Restart.Off it has no KeepAlive, so a unit that died stays
// stopped until the next login. ThrottleInterval is a.Restart.Pause.
//
// With a.Socket, launchd listens on it under the Sockets key "view" and
// runs the unit when it is first asked, never at login, and not again when
// it exits: the view, which leaves when idle. A Socket that
// is not a loopback IP and port writes no Sockets key, so nothing listens
// beyond loopback; the command checks it before.
func plist(a spec.ServiceUnit) []byte {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + esc(a.Label) + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	args := a.Args
	if args == nil {
		args = watchArgs(a)
	}
	for _, s := range append([]string{a.Skein}, args...) {
		b.WriteString("\t\t<string>" + esc(s) + "</string>\n")
	}
	b.WriteString(`	</array>
	<key>WorkingDirectory</key>
	<string>` + esc(a.Dir) + `</string>
	<key>EnvironmentVariables</key>
	<dict>
`)
	keys := make([]string, 0, len(a.Env))
	for k := range a.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		b.WriteString("\t\t<key>" + esc(k) + "</key>\n\t\t<string>" + esc(a.Env[k]) + "</string>\n")
	}
	b.WriteString(`	</dict>
	<key>StandardOutPath</key>
	<string>` + esc(a.Log) + `</string>
	<key>StandardErrorPath</key>
	<string>` + esc(a.Log) + `</string>
`)
	if a.Socket != "" {
		host, port, _ := loopback(a.Socket)
		if host != "" {
			b.WriteString(`	<key>Sockets</key>
	<dict>
		<key>view</key>
		<dict>
			<key>SockNodeName</key>
			<string>` + esc(host) + `</string>
			<key>SockServiceName</key>
			<string>` + esc(port) + `</string>
			<key>SockType</key>
			<string>stream</string>
		</dict>
	</dict>
`)
		}
	} else {
		b.WriteString(`	<key>RunAtLoad</key>
	<true/>
`)
		if !a.Restart.Off {
			b.WriteString(`	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
`)
		}
	}
	b.WriteString(`	<key>ThrottleInterval</key>
	<integer>` + pauseSeconds(a, launchdThrottle) + `</integer>
</dict>
</plist>
`)
	return b.Bytes()
}

// loopback is addr's host and port when it is a loopback IP and a port,
// and "" for both otherwise: a name, or 0.0.0.0, is never written.
func loopback(addr string) (host, port string, ok bool) {
	h, p, err := net.SplitHostPort(addr)
	if ip := net.ParseIP(h); err != nil || ip == nil || !ip.IsLoopback() || p == "" {
		return "", "", false
	}
	return h, p, true
}

// UnitHolds is whether the plist at path is body, byte for byte.
func (Host) UnitHolds(path string, body []byte) bool {
	have, err := os.ReadFile(path) //nolint:gosec // the person's own LaunchAgents
	return err == nil && bytes.Equal(have, body)
}

// launchdDefaultPath is the PATH launchd gives an agent that sets none.
const launchdDefaultPath = "/usr/bin:/bin:/usr/sbin:/sbin"

// UnitPath is the PATH for the launchd agent: skein's folder, then the
// folders where path finds tmux and each of programs, then path's own
// absolute folders, then launchd's default, each once. The watch's tmux
// sessions inherit it, so an agent runs with the PATH setup was run with.
func (Host) UnitPath(skein, path string, programs ...string) string {
	var dirs []string
	add := func(d string) {
		if filepath.IsAbs(d) && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	add(filepath.Dir(skein))
	for _, p := range append([]string{"tmux"}, programs...) { // the watch's own launcher
		for _, d := range filepath.SplitList(path) {
			if fi, err := os.Stat(filepath.Join(d, p)); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
				add(d)
				break
			}
		}
	}
	for _, d := range filepath.SplitList(path) {
		add(d)
	}
	for _, d := range filepath.SplitList(launchdDefaultPath) {
		add(d)
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}
