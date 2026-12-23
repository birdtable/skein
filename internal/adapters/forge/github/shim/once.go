package shim

// The creates that can be sent again: which of gh's calls one request makes, and what
// GitHub's refusal of one for its limit reads like.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// gh's verbs that make one thing with a text of its own.
const (
	verbCreate  = "create"
	verbComment = "comment"
	verbReview  = "review"
)

// tryMost is the most of a create's output that is kept: an answer is a page at most.
const tryMost = 4 << 20

// fileFlags are gh's flags that name the file of a text, "-" for stdin.
func fileFlags() []string { return []string{"-F", "--body-file"} }

// onceFlags are the flags, of gh's verb, that leave the call one request: those with a
// value and those without. Any other, a label, a reviewer or a project, may be a second
// request after the thing is made.
func onceFlags(verb string) (values, bare []string) {
	values = append(fileFlags(), "-b", "--body", "-R", "--repo")
	switch verb {
	case verbReview:
		bare = []string{"-a", "--approve", "-r", "--request-changes", "-c", "--comment"}
	case verbCreate:
		values = append(values, "-t", "--title", "-B", "--base", "-H", "--head")
		bare = []string{"-d", "--draft", "-f", "--fill", "--fill-first", "--fill-verbose", "--no-maintainer-edit"}
	}
	return values, bare
}

// given is what a call's flags give of the thing it makes: its title, its text, a text gh
// fills in or an approval that needs none, and whether the text is on stdin.
type given struct{ title, text, filled, stdin bool }

// value takes a flag that has one.
func (g *given) value(flag, value string) {
	file := slices.Contains(fileFlags(), flag)
	g.title = g.title || flag == "-t" || flag == "--title"
	g.text = g.text || file || flag == "-b" || flag == "--body"
	g.stdin = g.stdin || file && value == "-"
}

// bare takes a flag that has none.
func (g *given) bare(flag string) {
	g.filled = g.filled || strings.HasPrefix(flag, "--fill") || flag == "-f" || flag == "-a" || flag == "--approve"
}

// givenBy is what args give, the words after gh's verb, and whether every flag in them is
// one that leaves the call one request (onceFlags).
func givenBy(verb string, args []string) (g given, known bool) {
	values, bare := onceFlags(verb)
	for i := 0; i < len(args); i++ {
		flag, value, inline := strings.Cut(args[i], "=")
		switch {
		case slices.Contains(values, flag) && inline:
			g.value(flag, value)
		case slices.Contains(values, flag):
			if i++; i == len(args) {
				return given{}, false
			}
			g.value(flag, args[i])
		case slices.Contains(bare, args[i]):
			g.bare(flag)
		case strings.HasPrefix(args[i], "-"):
			return given{}, false
		}
	}
	return g, true
}

// once is whether args, a pull request's or an issue's comment, review or create, is one
// request with its text given, so gh asks nobody, and whether that text is on stdin.
func once(args []string) (one, stdin bool) {
	verb := args[1]
	if args[0] != "pr" && args[0] != "issue" || !slices.Contains([]string{verbComment, verbReview, verbCreate}, verb) {
		return false, false
	}
	g, known := givenBy(verb, args[2:])
	one = known && (g.filled || g.text && (g.title || verb != verbCreate))
	return one, one && g.stdin
}

// refusedForLimit is whether stderr, a failed create's, is GitHub's refusal for a limit of
// the login's: its secondary limits and its hour's say "rate limit", and its limit on
// what a login makes says that too, or that it was submitted too quickly.
func refusedForLimit(stderr []byte) bool {
	said := strings.ToLower(string(stderr))
	return strings.Contains(said, "rate limit") || strings.Contains(said, "submitted too quickly")
}

// Try runs the real gh with args, a call that is Once, in this process's folder and
// environment, with in as its stdin, and keeps what it writes.
func (CLI) Try(ctx context.Context, args []string, in []byte, limit time.Duration) (spec.ForgeTry, error) {
	path, err := Real(os.Getenv("PATH")) //nolint:forbidigo // the agent's own PATH, which the shim was found on
	if err != nil {
		return spec.ForgeTry{Code: 127}, err
	}
	c := proc.Cmd{Path: path, Args: args, Env: os.Environ(), Timeout: limit, MaxOutput: tryMost} //nolint:forbidigo // the agent's gh gets the agent's environment, whole
	if in != nil {
		c.Stdin = bytes.NewReader(in)
	}
	ctx, stop := proc.StopContext(ctx)
	defer stop()
	runcost.Started(runcost.Name("gh", args...))
	defer runcost.Trace("gh " + strings.Join(args[:min(len(args), 2)], " "))()
	r, err := proc.Run(ctx, c)
	t := spec.ForgeTry{Code: r.Code, Out: r.Stdout, Err: r.Stderr}
	switch {
	case err != nil:
		t.Code = 1
		return t, errors.Join(errors.New("gh was ended before it answered, so whether it made anything is not known: look before you send it again"), err)
	case r.Code != 0:
		t.Refused = refusedForLimit(r.Stderr)
	}
	return t, nil
}
