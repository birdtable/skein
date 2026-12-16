// Package shim is gh as an agent runs it, through skein's shim on the
// agent's PATH: a link named gh to the skein binary, which counts the
// call and then runs the real gh, the first one past the link on the PATH,
// with the agent's arguments, streams, folder and environment. It is the
// one place that reads gh's arguments for what a call asks (spec.ForgeCall),
// so nothing above the adapters names a flag of gh's. It is one of the
// places R8 lets run a program (gate/runs.txt).
package shim

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Program is the name the shim is linked as on the agent's PATH, and the
// program it runs.
const Program = "gh"

// gh's words the shim reads and writes more than once: the command that
// calls an endpoint, and its flag that keeps the answer.
const (
	cmdAPI    = "api"
	flagCache = "--cache"
)

// CLI is the build's spec.ForgeCLI: gh's arguments read, and the real gh run.
type CLI struct{}

// graphqlCommands are gh's commands that reach GitHub's GraphQL API for
// most of what they do; every other command, and gh api with a path,
// reaches its REST API.
func graphqlCommands() []string {
	return []string{"pr", "issue", "repo", "project", "status", "discussion"}
}

// writeVerbs are the subcommands that change something on GitHub.
func writeVerbs() []string {
	return []string{"create", "edit", "close", "reopen", "merge", "comment", "delete", "review", "ready",
		"lock", "unlock", "transfer", "pin", "unpin", "develop", "rerun", "cancel", "run", "enable", "disable",
		"set", "add", "remove", "upload", "sync", "fork", "archive", "unarchive", "rename"}
}

// apiValueFlags are gh api's flags that take a value, so the endpoint is
// the first argument that is neither one of them nor its value.
func apiValueFlags() []string {
	return []string{"-X", "--method", "-f", "--raw-field", "-F", "--field", "--input", "-H", "--header",
		"-q", "--jq", "-t", "--template", flagCache, "-p", "--preview", "--hostname"}
}

// apiWrites are gh api's flags that make a call write: a field or an
// input turns it into a POST.
func apiWrites() []string { return []string{"-f", "--raw-field", "-F", "--field", "--input"} }

// Of is what args, gh's arguments, ask.
func (CLI) Of(args []string) spec.ForgeCall {
	if len(args) == 0 {
		return spec.ForgeCall{API: spec.ForgeREST}
	}
	if args[0] == cmdAPI {
		return apiCall(args[1:])
	}
	c := spec.ForgeCall{API: spec.ForgeREST}
	if slices.Contains(graphqlCommands(), args[0]) {
		c.API = spec.ForgeGraphQL
	}
	if len(args) > 1 && slices.Contains(writeVerbs(), args[1]) {
		c.Write = true
	}
	c.Watch = slices.ContainsFunc(args, func(a string) bool {
		flag, _, _ := strings.Cut(a, "=")
		return flag == "--watch" || flag == "--interval"
	}) || (args[0] == "run" && len(args) > 1 && args[1] == "watch")
	return c
}

// apiCall is what gh api's arguments, after api, ask.
func apiCall(args []string) spec.ForgeCall {
	c, method := spec.ForgeCall{API: spec.ForgeREST}, ""
	endpoint := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		flag, value, inline := strings.Cut(a, "=")
		switch {
		case flag == "-X" || flag == "--method":
			if !inline && i+1 < len(args) {
				i++
				value = args[i]
			}
			method = strings.ToUpper(value)
		case slices.Contains(apiWrites(), flag):
			c.Write = true
			if !inline {
				i++
			}
		case slices.Contains(apiValueFlags(), flag):
			if !inline {
				i++
			}
		case endpoint == "" && !strings.HasPrefix(a, "-"):
			endpoint = a
		}
	}
	if endpoint == "graphql" {
		c.API = spec.ForgeGraphQL
	}
	if method != "" {
		c.Write = method != "GET" && method != "HEAD"
	}
	return c
}

// Cached is args with gh api's --cache ttl added, where args are a gh api
// GET of the REST API that carries no --cache of its own; args otherwise.
// gh keeps the answer in its own cache and reads it from there while it
// is fresh, so a loop of the same read costs one call a ttl.
func (c CLI) Cached(args []string, ttl time.Duration) []string {
	if ttl <= 0 || len(args) == 0 || args[0] != cmdAPI {
		return args
	}
	if call := c.Of(args); call.Write || call.API != spec.ForgeREST {
		return args
	}
	if slices.ContainsFunc(args, func(a string) bool { f, _, _ := strings.Cut(a, "="); return f == flagCache }) {
		return args
	}
	return append([]string{cmdAPI, flagCache, ttl.String()}, args[1:]...)
}

// Run runs the real gh with args, in this process's streams, folder and
// environment, forwarding go-proc's default signals to it (an interrupt, a
// quit, a hangup and a terminate), and is its exit status: 130 for gh an
// interrupt ended, 1 for another signal, 127 for no gh.
func (CLI) Run(ctx context.Context, args []string) (int, error) {
	path, err := Real(os.Getenv("PATH")) //nolint:forbidigo // the agent's own PATH, which the shim was found on
	if err != nil {
		return 127, err
	}
	runcost.Started(runcost.Name("gh", args...))
	defer runcost.Trace("gh " + strings.Join(args[:min(len(args), 2)], " "))()
	res, err := proc.Foreground(ctx, proc.Fore{
		Path: path,
		Args: args,
		Env:  os.Environ(), //nolint:forbidigo // the agent's gh gets the agent's environment, whole
	})
	switch {
	case res.End == proc.EndSignal && res.Signal == os.Interrupt:
		return 130, err
	case res.End == proc.EndSignal:
		return 1, err
	case res.End == proc.EndExited:
		return res.Code, err
	case err != nil:
		return 126, err
	}
	return 1, errors.New("gh's end could not be read")
}

// Link puts the shim in dir, made where it is missing: dir/gh, a link to
// this binary by its real path. A link there already to another path, a
// skein since replaced, is made again; anything else named gh there is
// left alone and refused, since skein never removes what it did not make.
func (CLI) Link(dir string) error {
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		return err
	}
	return linkIn(dir, self)
}

// linkIn is Link to self.
func linkIn(dir, self string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	at := filepath.Join(dir, Program)
	switch to, err := os.Readlink(at); {
	case err == nil && to == self:
		return nil
	case err == nil:
		if err := os.Remove(at); err != nil {
			return err
		}
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%s is there and is not skein's link: %w", at, err)
	}
	return os.Symlink(self, at)
}

// ErrNoGH is a PATH that holds no gh past the shim.
var ErrNoGH = errors.New("no gh is on the PATH past skein's shim: install gh, or put it on the PATH")

// Real is the gh to run on the PATH path: the first one that is not the
// shim, a link to this binary. Under go test it is only the program
// SKEIN_GH names, so a test never reaches GitHub.
func Real(path string) (string, error) {
	if p := os.Getenv("SKEIN_GH"); p != "" { //nolint:forbidigo // the test seam forge/github reads too
		return p, nil
	}
	if testing.Testing() {
		return "", errors.New("under go test, gh runs only the program SKEIN_GH names")
	}
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		return "", err
	}
	return realIn(path, self, lookIn)
}

// realIn is the first gh in path's folders, as look finds one, that does
// not lead to self.
func realIn(path, self string, look func(dir string) (string, bool)) (string, error) {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		p, ok := look(dir)
		if !ok {
			continue
		}
		if r, err := filepath.EvalSymlinks(p); err == nil && r == self {
			continue
		}
		return p, nil
	}
	return "", ErrNoGH
}

// lookIn is dir's gh, where it is a program this process may run.
func lookIn(dir string) (string, bool) {
	p, err := exec.LookPath(filepath.Join(dir, Program))
	return p, err == nil
}
