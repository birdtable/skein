package gate

import (
	"path"
	"slices"
	"strings"
)

// runners are the wrappers and shells go-shell reads through, each by its exact name after the
// last /.
func runners() []string {
	return []string{
		"command", "builtin", "exec", "time", "nice", "timeout", "nohup", "env", "sudo", "doas",
		"sh", "bash", "zsh", "dash", "ksh", "rbash", "ash", "mksh", "busybox",
	}
}

// Misnamed is the first program of line that is a wrapper or a shell named so that go-shell does
// not know it (an .exe, a backslash path, another letter case), "" for none. What such a one runs
// is not read. A line that can't be read at all is "" here: Gated holds it.
func Misnamed(line string) string {
	cmds, err := Read(line)
	if err != nil {
		return ""
	}
	for _, c := range cmds {
		if len(c.Words) == 0 {
			continue
		}
		w := c.Words[0]
		name := strings.TrimSuffix(strings.ToLower(w[strings.LastIndexAny(w, `/\`)+1:]), ".exe")
		if slices.Contains(runners(), name) && path.Base(w) != name {
			return w
		}
	}
	return ""
}
