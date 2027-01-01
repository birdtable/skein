// Command skein-hook is the small hook program: what Claude Code
// runs for each event of a session skein started, in place of the whole of
// skein. It reads the session's environment and the event, asks
// skein-engine on its socket and writes the answer out as it is; anything
// it does not answer that way, an ask the Engine gave no answer among them,
// it hands to skein beside it, on the same hook line, which decides it
// (hookask.Serve). The wait at a stop it runs itself (wait.go), on a read
// held at skein-engine, and starts skein only to look. It links no command tree, no config and no store, so
// its start and its memory are a fraction of skein's (task hook-gate).
// `skein-hook --version` says its build, as each program of a release does.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	goproc "github.com/birdtable/go-proc/proc"
	goversion "github.com/birdtable/go-run/version"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/kernel/buildname"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// version and commit are the build's stamp, set with -ldflags -X main.version
// and main.commit; empty in a build that stamps neither.
var (
	version = ""
	commit  = "" //nolint:gochecknoglobals // set by the linker, beside version
)

// versionLine is what --version says: the program and its build, the stamp
// first, else what Go recorded of the module.
func versionLine(stamped, commit string) string {
	r := goversion.Read()
	return spec.HookProgram + " " + buildname.From(buildname.Recorded{Version: r.Version, Commit: r.Commit, Modified: r.Modified}, stamped, commit).String()
}

func main() {
	goproc.NarrowUmask() // first: what a hook writes is its account's alone to write
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		_, _ = fmt.Fprintln(os.Stdout, versionLine(version, commit)) //nolint:errcheck // a closed stdout has no one left to tell
		return
	}
	code := hookask.Serve(context.Background(), args, hookask.Ports{
		Getenv: os.Getenv, In: os.Stdin, Out: os.Stdout, Err: os.Stderr,
		Elevated: goproc.Elevated(),
		State: func() (string, error) {
			d, err := dirs.ReadHere(os.Getenv)
			return d.State, err
		},
		Engine: func(state string) spec.EngineHook { return engineclient.HookAt(state) },
		HandOff: func(in io.Reader, h *hookask.Handed) int {
			skein, err := beside()
			return handOff(skein, err, args, handEnv(os.Environ(), h), in)
		},
		Look: func(in io.Reader) int {
			skein, err := beside()
			return handOff(skein, err, args, append(handEnv(os.Environ(), nil), hookask.EnvLook+"=1"), in)
		},
		Wait: waiting,
		Now:  time.Now,
	})
	os.Exit(code)
}

// handOff runs skein, the program beside this one (found says why it was
// not found), on args, the same hook line, with env, in as its stdin and
// its streams this program's, and is its exit status, within the entry's
// budget. A skein
// that can't be started refuses a tool call, exit 2 with why on stderr, as
// a hook that fails closed does, and lets any other event pass (R9): an
// Engine that is down must not let a tool call through for want of skein.
func handOff(skein string, found error, args, env []string, in io.Reader) int {
	event, guard := lineOf(args)
	err := found
	if err == nil {
		var r goproc.Result
		r, err = goproc.Run(context.Background(), goproc.Cmd{Path: skein, Args: args, Env: env, Stdin: in,
			Stdout: os.Stdout, Stderr: os.Stderr, Stream: true, MaxOutput: maxOutput,
			Timeout: time.Duration(hookask.Budget(event, guard)) * time.Second})
		if r.Code >= 0 {
			return r.Code
		}
	}
	if event != hookask.EvPreToolUse {
		return 0
	}
	_, _ = fmt.Fprintf(os.Stderr, "skein-hook couldn't run skein beside it, so this tool call is refused and nothing ran: %v. Retrying won't help: tell your lead.\n", err)
	return 2
}

// maxOutput is what skein's hook may write on each stream: a brief is
// under Claude's 10,000 characters, and a decision a line.
const maxOutput = 4 << 20

// handEnv is environ with EnvAsked carrying h, and no other EnvAsked and no
// EnvLook: one this program was started with is none it made.
func handEnv(environ []string, h *hookask.Handed) []string {
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		return strings.HasPrefix(kv, hookask.EnvAsked+"=") || strings.HasPrefix(kv, hookask.EnvLook+"=")
	})
	if h != nil {
		env = append(env, hookask.EnvAsked+"="+h.Encode())
	}
	return env
}

// lineOf is the event and the guard word of a hook line, `hook <runtime>
// <event> [guard]`, "" for what it does not hold.
func lineOf(args []string) (event, guard string) {
	if len(args) > 2 {
		event = args[2]
	}
	if len(args) > 3 {
		guard = args[3]
	}
	return event, guard
}

// beside is the skein of the release this program is of.
func beside() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return programs.Beside(exe, programs.Skein()), nil
}
