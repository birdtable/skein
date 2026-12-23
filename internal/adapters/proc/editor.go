package proc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ErrNoEditor is a person who named no editor: neither VISUAL nor EDITOR is set.
var ErrNoEditor = errors.New("set EDITOR to the editor you want files opened in")

// Edit opens the file at path in the person's own editor, on this process's own
// terminal, and returns once that editor does. It opens at line where line is
// not 0 and the editor is one whose way of taking a line is known.
func Edit(ctx context.Context, path string, line int) error {
	named := os.Getenv("VISUAL")
	if named == "" {
		named = os.Getenv("EDITOR")
	}
	argv := editorLine(named, path, line, func(p string) bool { _, err := exec.LookPath(p); return err == nil })
	if len(argv) == 0 {
		return ErrNoEditor
	}
	c := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...) //nolint:forbidigo,gosec // the person's own editor, by the variable they set, in the terminal's own process group
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(argv[0]), err)
	}
	return nil
}

// editorLine is the command that opens path at line in the editor named, which is
// a program, whose path may hold spaces, or a program and its flags. nil for none.
func editorLine(named, path string, line int, runs func(string) bool) []string {
	argv := []string{strings.TrimSpace(named)}
	if argv[0] == "" {
		return nil
	}
	if !runs(argv[0]) {
		argv = strings.Fields(named)
	}
	name := strings.ToLower(filepath.Base(filepath.ToSlash(argv[0])))
	name = strings.TrimSuffix(name, filepath.Ext(name))
	switch {
	case line > 0 && slices.Contains([]string{"vi", "vim", "nvim", "nano", "emacs", "micro", "hx", "helix"}, name):
		if name == "hx" || name == "helix" {
			return append(argv, path+":"+strconv.Itoa(line))
		}
		return append(argv, "+"+strconv.Itoa(line), path)
	case line > 0 && slices.Contains([]string{"code", "code-insiders", "codium", "cursor"}, name):
		return append(argv, "--goto", path+":"+strconv.Itoa(line))
	}
	return append(argv, path)
}
