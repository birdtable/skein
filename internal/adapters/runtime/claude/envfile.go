package claude

// The PATH a session start hands Claude for the session's commands: Claude
// sources the file CLAUDE_ENV_FILE names, which it gives SessionStart
// hooks, before each Bash command it runs, so a folder exported there comes
// first on that command's PATH. skein puts the forge program's shim
// there; the launch line and settings.json are untouched.
//
// The file is read by a POSIX shell on every system: where the system's
// own separator is \, that shell is Git Bash, which splits PATH at each
// colon and finds nothing in a folder written C:\..., so the folder is
// written as that shell names it (shellDir).

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// envFileVar is the variable Claude names the session's env file in.
const envFileVar = "CLAUDE_ENV_FILE"

// putPath writes an export of dirs first on the PATH into the env file at
// file, once: a line already there, from an earlier start of the same
// session, is not written again. No file, or no dirs, writes nothing.
func putPath(file string, dirs []string) error {
	if file == "" || len(dirs) == 0 {
		return nil
	}
	quoted := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if d == "" || strings.ContainsAny(d, "\n\x00") {
			return fmt.Errorf("%q is no folder to put on the PATH", d)
		}
		d = shellDir(d, filepath.Separator)
		quoted = append(quoted, "'"+strings.ReplaceAll(d, "'", `'\''`)+"'")
	}
	line := []byte("export PATH=" + strings.Join(quoted, ":") + `:"$PATH"` + "\n")
	held, err := os.ReadFile(file) //nolint:gosec // the file Claude named for this session's hooks
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if bytes.Contains(held, line) {
		return nil
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the file Claude named for this session's hooks
	if err != nil {
		return err
	}
	_, werr := f.Write(line)
	return errors.Join(werr, f.Close())
}

// shellDir is the folder d as the POSIX shell that reads the env file names
// it, on a system whose separator is sep. Where sep is / it is d. Where it
// is \, a folder on a drive, C:\Users\someone, is /c/Users/someone, the drive's
// letter in lower case, as Git Bash mounts each drive; a share,
// \\someone\share\dir, is //someone/share/dir; and anything else has its \ written
// /. Measured in Git Bash 2.x: a PATH entry written C:\dir or C:/dir finds
// nothing, and /c/dir finds the program.
func shellDir(d string, sep rune) string {
	if sep != '\\' {
		return d
	}
	if len(d) >= 2 && d[1] == ':' && (d[0] >= 'a' && d[0] <= 'z' || d[0] >= 'A' && d[0] <= 'Z') {
		d = "/" + strings.ToLower(d[:1]) + d[2:]
	}
	return strings.ReplaceAll(d, `\`, "/")
}

// envFile is the env file Claude named for this hook, "" for none.
func envFile() string { return os.Getenv(envFileVar) } //nolint:forbidigo // the hook's own environment, where Claude names the file
