package claudebg

// The claude launcher's runner: the one place it runs claude (R8). Under go
// test only the fake SKEIN_CLAUDE names runs. Its run and ExitError are its
// own, in run.go, as tmux's are.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// envWord opens an argv that names the folder and the environment its
// command runs with, as env(1) reads one: Exec reads it itself.
const envWord = "env"

// The limits a claude command runs under.
const (
	// ExecTimeout is the longest one claude command may take: the first
	// background start of a login also starts claude's own service.
	ExecTimeout = 60 * time.Second
	// ExecMaxOutput is the most read back: a list of a few hundred sessions.
	ExecMaxOutput = 4 << 20
)

// The ways Exec refuses, each kept as the cause.
var (
	ErrClaudeInTest = errors.New("a test never runs the machine's claude: set SKEIN_CLAUDE to a fake")
	ErrNoClaude     = errors.New("claude is not installed, or not on PATH")
	ErrEnvWords     = errors.New("the words after env are not a folder, a variable and a command")
)

// claudePath is the claude to run: SKEIN_CLAUDE when it is set, which must
// be an absolute path, or claude on PATH. Under go test only SKEIN_CLAUDE
// runs.
func claudePath() (string, error) {
	if p := os.Getenv("SKEIN_CLAUDE"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("SKEIN_CLAUDE=%q is not an absolute path", p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", ErrClaudeInTest
	}
	p, err := exec.LookPath(Name)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoClaude, err)
	}
	return p, nil
}

// around is where and with what a command runs: its folder, "" for skein's
// own, the variables added to skein's environment, each NAME=value, and
// the names taken out of it.
type around struct {
	dir   string
	set   []string
	unset []string
}

// envName is a variable's name as a start writes one.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// split reads argv's leading env words, `env [-C dir] [-u NAME] [NAME=value]
// ... command`, into an around and the command after them. An argv with no
// env word is the command as it is.
func split(argv []string) (around, []string, error) {
	var a around
	if len(argv) == 0 || argv[0] != envWord {
		return a, argv, nil
	}
	i := 1
	for ; i < len(argv); i++ {
		w := argv[i]
		name, _, assigns := strings.Cut(w, "=")
		switch {
		case w == "-C" || w == "-u":
			if i+1 == len(argv) || argv[i+1] == "" {
				return a, nil, fmt.Errorf("%q: %w: %s names nothing", argv, ErrEnvWords, w)
			}
			i++
			if w == "-C" {
				a.dir = argv[i]
			} else {
				a.unset = append(a.unset, argv[i])
			}
		case strings.HasPrefix(w, "-"):
			return a, nil, fmt.Errorf("%q: %w: %s", argv, ErrEnvWords, w)
		case assigns && envName.MatchString(name):
			a.set = append(a.set, w)
		default:
			return a, argv[i:], nil
		}
	}
	return a, nil, fmt.Errorf("%q: %w: no command", argv, ErrEnvWords)
}

// engineFleetVar and watchUnitVar are the Engine's marks on its worker's own environment. A
// session the worker starts would inherit them and take itself for the
// worker, so no claude skein runs is given them, as the tmux launcher gives
// no session them. Their home is the Engine that sets them.
const (
	engineFleetVar = "SKEIN_ENGINE_FLEET"
	watchUnitVar   = "SKEIN_WATCH_UNIT"
)

// environ is skein's environment as a's command gets it, less the Engine's
// markers. A name is taken out as it is spelled.
func (a around) environ() []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(a.unset, name) && name != engineFleetVar && name != watchUnitVar {
			out = append(out, kv)
		}
	}
	return append(out, a.set...)
}

// Exec is the Runner that runs claude: argv must be claude's, as argv and
// never a shell string, under ExecTimeout and ExecMaxOutput, with stdin
// closed. A leading env word is read here, into the command's folder and
// environment: no program called env runs, and Windows has none.
func Exec(ctx context.Context, argv []string) ([]byte, error) {
	a, rest, err := split(argv)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 || rest[0] != Name {
		return nil, fmt.Errorf("%q: %w", argv, ErrNotClaude)
	}
	path, err := claudePath()
	if err != nil {
		return nil, err
	}
	return run(ctx, path, a, rest, ExecTimeout, ExecMaxOutput)
}
