package service

// The unit half of the Service on Linux: the marker line of the systemd
// user unit that runs the Engine, which go-proc/service renders, writes to
// the user's systemd folder and has systemctl --user enable and start, and
// the program it runs.

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"
)

// unitMarker is the line every unit skein writes starts with: skein edits
// and removes no unit file of its names without it, or without
// watchMarker, the line a project's own watch unit from before the Engine
// starts with.
const (
	unitMarker  = "# Written by skein: skein edits and removes no unit without this line."
	watchMarker = "# Written by skein for a project's watch: skein edits and removes no unit without this line."
)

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

// written is whether body is a unit skein wrote: its first line is the
// marker, or a project's watch unit's from before the Engine.
func written(body []byte) bool {
	first, _, _ := bytes.Cut(body, []byte("\n"))
	return string(first) == unitMarker || string(first) == watchMarker
}
