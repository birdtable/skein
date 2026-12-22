package claude

// Whether a session may ask skein's Engine by Claude's own http hook
// (hooks, HTTP hook fields), which starts no process for a tool call.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// httpHookFrom is the first Claude Code whose hooks take onFailure, without
// which an Engine that is down would let a tool call through (R9).
var httpHookFrom = []int{2, 1, 295} //nolint:gochecknoglobals // a constant list

// AsksOverHTTP is nil where a session of Claude Code at version, with its
// config home and its folder dir, on system (a GOOS name), runs an http hook
// to this machine as skein needs it, and else why not: a version before
// httpHookFrom or not read, a Bash sandbox, which holds the session's network
// too, or a setting that limits which http hooks run or what they carry. A
// settings file that is there and can't be read is one of those: what it
// says is not known.
func (Plugin) AsksOverHTTP(version, system, home, dir string) error {
	if !fromVersion(version, httpHookFrom) {
		return fmt.Errorf("an http hook needs Claude Code 2.1.295 or later, and this one says %q", version)
	}
	if home == "" {
		return errors.New("its config home is unread, so whether its settings allow an http hook is too")
	}
	files := []string{filepath.Join(home, "settings.json")}
	if dir != "" {
		files = append(files, filepath.Join(dir, ".claude", "settings.json"), filepath.Join(dir, ".claude", "settings.local.json"))
	}
	if p := ManagedPath(system); p != "" {
		files = append(files, p)
	}
	for _, f := range files {
		b, err := readNoWait(f, MaxSettings)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("whether its settings allow an http hook was not read: %w", err)
		}
		var s struct {
			Sandbox struct {
				Enabled bool `json:"enabled"`
			} `json:"sandbox"`
			URLs json.RawMessage `json:"allowedHttpHookUrls"`
			Vars json.RawMessage `json:"httpHookAllowedEnvVars"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("whether its settings allow an http hook was not read: %s: %w", f, err)
		}
		switch {
		case s.Sandbox.Enabled:
			return fmt.Errorf("%s turns the Bash sandbox on, which holds the network", f)
		case s.URLs != nil:
			return fmt.Errorf("%s limits http hooks with allowedHttpHookUrls", f)
		case s.Vars != nil:
			return fmt.Errorf("%s limits http hooks with httpHookAllowedEnvVars", f)
		}
	}
	return nil
}

// fromVersion is whether v is least or later, by its three numbers; a build
// of least itself with a suffix, such as a release candidate, is before it.
func fromVersion(v string, least []int) bool {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return false
	}
	last := strings.IndexFunc(parts[2], func(r rune) bool { return r < '0' || r > '9' })
	suffix := last >= 0
	if suffix {
		parts[2] = parts[2][:last]
	}
	got := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		got[i] = n
	}
	c := slices.Compare(got, least)
	return c > 0 || (c == 0 && !suffix)
}
