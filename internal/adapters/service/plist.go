package service

// The unit half of the Service on macOS: what the plist launchd loads
// runs, and the PATH it runs with. go-proc/service renders and writes it.

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-proc/proc"
)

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

// UnitHolds is whether the plist at path is body, byte for byte.
func (Host) UnitHolds(path string, body []byte) bool {
	have, err := os.ReadFile(path) //nolint:gosec // the person's own LaunchAgents
	return err == nil && bytes.Equal(have, body)
}

// launchdDefaultPath is the PATH launchd gives an agent that sets none.
const launchdDefaultPath = "/usr/bin:/bin:/usr/sbin:/sbin"

// UnitPath is the PATH for the launchd agent: skein's folder, then the
// folders where path finds tmux and each of programs, then path's own
// absolute folders, then launchd's default, each once. The Engine's tmux
// sessions inherit it, so an agent runs with the PATH setup was run with.
func (Host) UnitPath(skein, path string, programs ...string) string {
	var dirs []string
	add := func(d string) {
		if filepath.IsAbs(d) && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	add(filepath.Dir(skein))
	for _, p := range append([]string{"tmux"}, programs...) { // the Engine's own launcher
		for _, d := range filepath.SplitList(path) {
			if hit, err := proc.OnPath(p, d); err == nil && hit.Program+hit.Script != "" {
				add(d)
				break
			}
		}
	}
	for _, d := range filepath.SplitList(path) {
		add(d)
	}
	// launchd's own folders, whole on the system that reads the plist.
	for d := range strings.SplitSeq(launchdDefaultPath, ":") {
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}
