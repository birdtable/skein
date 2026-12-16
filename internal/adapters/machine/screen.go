package machine

// The screen as the OS says it, for the GUI guard: whether the
// console session is locked and how long since a person typed or moved the
// pointer, from ioreg, and the app in front, from lsappinfo, the two programs
// this file runs (R8). A machine with neither, or output that does not read,
// says what it could not read, never "unlocked" or "idle" (R5): the guard
// then lets the call through and records why (R9).

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ioreg reads the console users and the HID system; lsappinfo the front app.
const (
	ioreg     = "ioreg"
	lsappinfo = "lsappinfo"
)

// screenTimeout bounds one program's run, and screenMaxOutput what is read
// back: each answers in milliseconds, with a few lines.
const (
	screenTimeout   = 2 * time.Second
	screenMaxOutput = 256 << 10
)

// run runs program with args and gives what it printed.
type run func(ctx context.Context, program string, args ...string) ([]byte, error)

// Screen is the screen now; front reads the app in front too.
func Screen(ctx context.Context, front bool) spec.Screen { return screenOf(ctx, front, runProgram) }

// screenOf is the Screen as r reads it.
func screenOf(ctx context.Context, front bool, r run) spec.Screen {
	var s spec.Screen
	unread := func(what string, err error) { s.Unread = append(s.Unread, what+": "+err.Error()) }
	if out, err := r(ctx, ioreg, "-n", "Root", "-d1", "-k", "IOConsoleUsers"); err != nil {
		unread("the lock", err)
	} else if locked, err := parseLocked(out); err != nil {
		unread("the lock", err)
	} else {
		s.Locked = &locked
	}
	if out, err := r(ctx, ioreg, "-c", "IOHIDSystem", "-d", "4", "-k", "HIDIdleTime"); err != nil {
		unread("the idle time", err)
	} else if idle, err := parseIdle(out); err != nil {
		unread("the idle time", err)
	} else {
		s.Idle = &idle
	}
	if front {
		asn, err := r(ctx, lsappinfo, "front")
		if err == nil {
			var out []byte
			if out, err = r(ctx, lsappinfo, "info", "-only", "name", strings.TrimSpace(string(asn))); err == nil {
				s.Front, err = parseFront(out)
			}
		}
		if err != nil {
			unread("the app in front", err)
		}
	}
	return s
}

var (
	consoleUsers = regexp.MustCompile(`"IOConsoleUsers" = \(`)
	screenLocked = regexp.MustCompile(`"CGSSessionScreenIsLocked"=Yes`)
	idleTime     = regexp.MustCompile(`"HIDIdleTime" = (\d+)`)
	displayName  = regexp.MustCompile(`"LSDisplayName"="([^"]*)"`)
	firstName    = regexp.MustCompile(`^"([^"]+)"`)
)

// parseLocked is whether ioreg's console users say the screen is locked: a
// session marked locked is, and a list with none marked is not.
func parseLocked(b []byte) (bool, error) {
	if !consoleUsers.Match(b) {
		return false, errors.New(ioreg + " listed no console session")
	}
	return screenLocked.Match(b), nil
}

// parseIdle is the HID system's idle time, which ioreg gives in nanoseconds.
func parseIdle(b []byte) (time.Duration, error) {
	m := idleTime.FindSubmatch(b)
	if m == nil {
		return 0, errors.New(ioreg + " gave no HIDIdleTime")
	}
	ns, err := strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s gave HIDIdleTime %s: %w", ioreg, m[1], err)
	}
	return time.Duration(ns), nil
}

// parseFront is the app's name in lsappinfo's info: its display name, or the
// quoted name its first line opens with.
func parseFront(b []byte) (string, error) {
	if m := displayName.FindSubmatch(b); m != nil && len(m[1]) > 0 {
		return string(m[1]), nil
	}
	if m := firstName.FindSubmatch(b); m != nil {
		return string(m[1]), nil
	}
	return "", errors.New(lsappinfo + " named no app")
}

// runProgram runs program, found on PATH, with no environment of its own.
// Under go test it runs nothing, so a test never reads the machine's screen.
func runProgram(ctx context.Context, program string, args ...string) ([]byte, error) {
	if testing.Testing() {
		return nil, errors.New("under go test, the screen is read only through a fake")
	}
	path, err := screenTool(program)
	if err != nil {
		return nil, err
	}
	runcost.Started(runcost.Name(path, args...))
	defer runcost.Trace(program + " " + strings.Join(args[:min(len(args), 1)], " "))()
	r, err := gp.Run(ctx, gp.Cmd{Path: path, Args: args, Timeout: screenTimeout, MaxOutput: screenMaxOutput})
	switch {
	case err != nil:
		return nil, err
	case r.Code != 0:
		return nil, fmt.Errorf("%s exited %d", program, r.Code)
	}
	return r.Stdout, nil
}

// screenTool is program's path on PATH, by its own name, so the check that
// holds the tree to gate/runs.txt sees which programs this file runs (R8).
func screenTool(program string) (string, error) {
	var path string
	var err error
	switch program {
	case ioreg:
		path, err = exec.LookPath(ioreg)
	case lsappinfo:
		path, err = exec.LookPath(lsappinfo)
	default:
		return "", fmt.Errorf("%s is not a program the screen reader runs", program)
	}
	if err != nil {
		return "", fmt.Errorf("%s is not on PATH", program)
	}
	return path, nil
}
