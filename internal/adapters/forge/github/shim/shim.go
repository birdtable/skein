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
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/adapters/forge/github"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Program is the name the shim is linked as on the agent's PATH, and the
// program it runs.
const Program = "gh"

// gh's words the shim reads and writes more than once: the command that
// calls an endpoint, its flag that keeps the answer, and those a read may
// carry.
const (
	cmdAPI     = "api"
	flagCache  = "--cache"
	flagMethod = "--method"
	flagHeader = "--header"
	flagJQ     = "--jq"
)

// CLI is the build's spec.ForgeCLI: gh's arguments read, and the real gh run.
type CLI struct {
	// Skein is the skein the shim starts, by its full path, "" for the
	// running program.
	Skein string
	// Kept is the folder where reads are kept to be asked again by their
	// version (reread.go), "" for none. It is the agent's own, and holds
	// nothing else: what is in it is let go by age (letGo).
	Kept string
	// Terminal is whether this process prints to a terminal, asked as a read
	// is about to be kept; nil for one that never does.
	Terminal func() bool
	// out and errOut are where a kept read is printed, nil for this
	// process's own streams: a test's.
	out, errOut *os.File
}

// graphqlCommands are gh's commands that reach GitHub's GraphQL API for
// most of what they do; every other command, and gh api with a path,
// reaches its REST API.
func graphqlCommands() []string {
	return []string{"pr", "issue", "repo", "project", "status", "discussion"}
}

// writeVerbs are the subcommands that change something on GitHub.
func writeVerbs() []string {
	return []string{verbCreate, "edit", "close", "reopen", "merge", verbComment, "delete", verbReview, "ready",
		"lock", "unlock", "transfer", "pin", "unpin", "develop", "rerun", "cancel", "run", "enable", "disable",
		"set", "add", "remove", "upload", "sync", "fork", "archive", "unarchive", "rename"}
}

// createVerbs are the write verbs that make something people see, which
// GitHub limits for a login apart from its hour's calls.
func createVerbs() []string { return []string{verbCreate, verbComment, verbReview, "fork"} }

// createsBeside are the flags that have another write verb comment too: a
// pull request or an issue closed or reopened with a word.
func createsBeside() []string { return []string{"-c", "--comment"} }

// creates is whether gh's command and verb, args, make something.
func creates(args []string) bool {
	if slices.Contains(createVerbs(), args[1]) {
		return true
	}
	return (args[1] == "close" || args[1] == "reopen") && slices.ContainsFunc(args[2:], func(a string) bool {
		flag, _, _ := strings.Cut(a, "=")
		return slices.Contains(createsBeside(), flag)
	})
}

// apiValueFlags are gh api's flags that take a value, so the endpoint is
// the first argument that is neither one of them nor its value.
func apiValueFlags() []string {
	return []string{"-X", flagMethod, "-f", "--raw-field", "-F", "--field", "--input", "-H", flagHeader,
		"-q", flagJQ, "-t", "--template", flagCache, "-p", "--preview", "--hostname"}
}

// verbFirst is args with a -R or --repo that stands before gh's verb moved
// behind it, as gh takes it in either place; args otherwise.
func verbFirst(args []string) []string {
	var words, repo []string
	i := 0
	for ; i < len(args) && len(words) < 2; i++ {
		switch a := args[i]; {
		case a == "-R" || a == "--repo":
			repo = append(repo, args[i:min(i+2, len(args))]...)
			i++
		case strings.HasPrefix(a, "-R") || strings.HasPrefix(a, "--repo="):
			repo = append(repo, a)
		case strings.HasPrefix(a, "-"):
			return args
		default:
			words = append(words, a)
		}
	}
	if repo == nil {
		return args
	}
	return slices.Concat(words, repo, args[min(i, len(args)):])
}

// Of is what args, gh's arguments, ask.
func (CLI) Of(args []string) spec.ForgeCall {
	args = verbFirst(args)
	if local(args) {
		return spec.ForgeCall{API: spec.ForgeREST, Local: true}
	}
	if args[0] == cmdAPI {
		return apiCall(args[1:])
	}
	c := spec.ForgeCall{API: spec.ForgeREST}
	if slices.Contains(graphqlCommands(), args[0]) {
		c.API = spec.ForgeGraphQL
	}
	if len(args) > 1 && slices.Contains(writeVerbs(), args[1]) {
		c.Write, c.Create = true, creates(args)
		c.Once, c.Stdin = once(args)
	}
	c.Watch = slices.ContainsFunc(args, func(a string) bool {
		flag, _, _ := strings.Cut(a, "=")
		return flag == "--watch" || flag == "--interval"
	}) || (args[0] == "run" && len(args) > 1 && args[1] == "watch")
	return c
}

// local is whether gh answers args without asking GitHub: no command, a
// command that reads or writes only the machine, a token or credential
// read, or any command's help or version. auth status asks GitHub.
func local(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "config", "alias", "completion", "help", "version":
		return true
	case "auth":
		if len(args) > 1 && (args[1] == "token" || args[1] == "git-credential") {
			return true
		}
	}
	// What follows -- is not gh's own to read.
	if end := slices.Index(args, "--"); end >= 0 {
		args = args[:end]
	}
	return slices.Contains(args, "--help") || slices.Contains(args, "--version")
}

// apiCall is what gh api's arguments, after api, ask. A POST of the REST API
// makes something, as far as its arguments say, and so does a GraphQL
// mutation; one whose query is in a file is not read, and is no create. A
// REST create is one request, and a mutation may hold several.
func apiCall(args []string) spec.ForgeCall {
	c, method := spec.ForgeCall{API: spec.ForgeREST}, ""
	endpoint, mutates := "", false
	for i := 0; i < len(args); i++ {
		a := args[i]
		flag, value, inline := github.APIArg(a)
		switch {
		case slices.Contains(github.MethodFlags(), flag):
			if !inline && i+1 < len(args) {
				i++
				value = args[i]
			}
			method = strings.ToUpper(value)
		case slices.Contains(github.FieldFlags(), flag):
			c.Write = true
			if !inline && i+1 < len(args) {
				value = args[i+1]
			}
			if !inline {
				i++
			}
			c.Stdin = c.Stdin || value == "-" || strings.HasSuffix(value, "=@-")
			query, isQuery := strings.CutPrefix(value, "query=")
			mutates = mutates || isQuery && strings.HasPrefix(strings.TrimSpace(query), "mutation")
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
		c.Write = !github.ReadMethod(method)
	}
	c.Create = c.Write && (method == "" || method == "POST") && (c.API == spec.ForgeREST || mutates)
	c.Once = c.Create && c.API == spec.ForgeREST
	c.Stdin = c.Stdin && c.Once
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
//
// A read that can be asked by its version is (byVersion), and prints the same.
func (c CLI) Run(ctx context.Context, args []string) (int, error) {
	path, err := Real(os.Getenv("PATH")) //nolint:forbidigo // the agent's own PATH, which the shim was found on
	if err != nil {
		return 127, err
	}
	if c.Kept != "" { // at every call of gh, so a read asked once does not outlive keptFor
		letGo(c.Kept, time.Now())
	}
	if c.byVersion(args) && !c.toATerminal() {
		code, done, err := c.read(ctx, path, args)
		if done {
			return code, err
		}
		args = uncached(args)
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
//
// The shim carries this binary's own suffix where it has the one a system
// needs to run a program (Name), and where the account may make no link it
// is a second name of this binary's file, a hard link, with a marker beside
// it that says skein made it and the sum of its bytes, so one to a skein
// since replaced is made again as a link is, and a gh a person put there
// since is not taken for it.
func (c CLI) Link(dir string) error {
	self, err := c.Skein, error(nil)
	if self == "" {
		self, err = os.Executable()
	}
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		return err
	}
	return linkIn(dir, self)
}

// linkIn is Link to self.
func linkIn(dir, self string) error { return linkWith(dir, self, os.Symlink) }

// linkWith is linkIn, making a link through symlink, which a test has
// refuse as an account that may make none is refused.
func linkWith(dir, self string, symlink func(to, at string) error) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	at := filepath.Join(dir, Name())
	mark := filepath.Join(dir, "."+Name()+markSuffix)
	switch to, err := os.Readlink(at); {
	case err == nil && to == self:
		return nil
	case err == nil:
		if err := os.Remove(at); err != nil {
			return err
		}
	case errors.Is(err, os.ErrNotExist):
	case sameFile(at, self):
		return nil
	default:
		own, merr := made(at, mark)
		if merr != nil {
			return fmt.Errorf("whether %s is skein's shim could not be read: %w", at, merr)
		}
		if !own {
			return fmt.Errorf("%s is there and is not skein's link: %w", at, err)
		}
		if err := os.Remove(at); err != nil {
			return err
		}
	}
	linkErr := symlink(self, at)
	if linkErr == nil {
		if err := os.Remove(mark); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	// An account that may make no link gives the shim as a second name of
	// the binary's own file, which runs as the binary does.
	if err := os.Link(self, at); err != nil {
		return fmt.Errorf("%s could be made neither a link to %s (%w) nor a second name of it (%w)", at, self, linkErr, err)
	}
	sum, err := sumOf(at)
	if err != nil {
		return err
	}
	return write.File(mark, []byte("skein made "+Name()+" here, a second name of "+self+"\n"+sum+"\n"), write.Mode(0o600))
}

// markSuffix ends the name of the marker beside a shim that is a second
// name of the binary and no link, which no Readlink can tell from a
// stranger's gh.
const markSuffix = ".skein"

// Name is the shim's file name: Program, as this system names a program's
// file, so the shim runs wherever the binary it leads to does.
func Name() string { return proc.LocalFileName(Program) }

// Started is whether a program started as arg0 was started through the shim.
func Started(arg0 string) bool { return proc.LocalProgramName(arg0) == Program }

// sameFile is whether a and b are two names of one file, as the file
// system says.
func sameFile(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// made is whether the file at is the one the marker mark was written for:
// the marker holds the sum of its bytes. A marker alone says only that skein
// once made a file there.
func made(at, mark string) (bool, error) {
	b, err := os.ReadFile(mark) //nolint:gosec // the marker beside the shim, in skein's own folder
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sum, err := sumOf(at)
	if err != nil {
		return false, err
	}
	return strings.HasSuffix(string(b), "\n"+sum+"\n"), nil
}

// sumOf is the sum of the bytes of the file at path, as a marker holds it.
func sumOf(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // the shim, in skein's own folder
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256 %x", h.Sum(nil)), nil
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
// not lead to self and is not self's file by another name.
func realIn(path, self string, look func(dir string) (string, bool)) (string, error) {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		p, ok := look(dir)
		if !ok {
			continue
		}
		if r, err := filepath.EvalSymlinks(p); err == nil && r == self || sameFile(p, self) {
			continue // the shim: a link to self, or a second name of its file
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
