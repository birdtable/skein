package claude

// The PATH a session start hands Claude for the session's commands: Claude
// sources the file CLAUDE_ENV_FILE names, which it gives SessionStart
// hooks, before each Bash command it runs, so a folder exported there comes
// first on that command's PATH (#3586). skein puts the forge program's shim
// there; the launch line and settings.json are untouched.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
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

// envFile is the env file Claude named for this hook, "" for none.
func envFile() string { return os.Getenv(envFileVar) } //nolint:forbidigo // the hook's own environment, where Claude names the file
