package gitread

// A-1 of doctor's table (G-603): whether the machine's own git
// login reaches a roster repo, read with ls-remote, which writes nothing.
// It reads presence only: which credential helper is set, never what it
// holds (R6), and it never prompts, so a missing login is a reading, not a
// question to a person.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// AccessTimeout bounds one ls-remote.
const AccessTimeout = 15 * time.Second

// unreachable are git's words for a remote it could not ask, which say
// nothing of the access.
var unreachable = []string{"could not resolve", "failed to connect", "timed out", "connection refused", "network is unreachable", "no route to host"}

// LsRemote reads whether the login on this machine reaches repo at u:
// Yes when ls-remote answers, No in git's words when it refuses, and
// Unread when the remote could not be asked.
// It logs in as the account (loginWrite).
func LsRemote(ctx context.Context, repo, u string) access.Access {
	a := access.Access{Check: access.Git, Of: repo, Where: credentialWhere(ctx, u)}
	kind := remoteURL()
	val, err := kind.Value(u)
	if err != nil {
		a.Got, a.Detail = spec.Unread, "ls-remote: "+err.Error()
		return a
	}
	v := gitrun.Verb{Name: "ls-remote", Args: append(words("ls-remote", "--"), gitrun.Slot(kind), gitrun.Word("HEAD")),
		Max: maxRead, Writes: true, Transports: transports(), Login: true, Deadline: AccessTimeout}
	_, err = loginWrite(ctx, AccessTimeout, os.TempDir(), v, loginEnv(ctx), val)
	ex, exited := errors.AsType[*gitrun.Exited](err)
	switch {
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		a.Got, a.Detail = spec.Unread, fmt.Sprintf("ls-remote did not answer within %s", AccessTimeout)
	case err == nil:
		a.Got = spec.Yes
	case !exited:
		a.Got, a.Detail = spec.Unread, "ls-remote: "+strings.TrimPrefix(err.Error(), "git ls-remote: ")
	default:
		stderr := bytes.NewBuffer(ex.Stderr)
		said := gitSaid(stderr.String())
		a.Got, a.Detail = spec.No, "ls-remote: "+said
		// read from all of git's words, not the line kept: a long path in
		// the first line pushes the reason past the cut (B-674)
		all := strings.ToLower(stderr.String())
		for _, w := range unreachable {
			if strings.Contains(all, w) {
				a.Got = spec.Unread
			}
		}
	}
	return a
}

// gitSaid is the first line of git's stderr, without its "fatal: " or
// "remote: ", at most 200 bytes.
func gitSaid(stderr string) string {
	said := "git refused, saying nothing"
	for _, l := range strings.Split(stderr, "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(l), "fatal: "), "remote: ")); l != "" {
			said = l
			break
		}
	}
	if len(said) > 200 {
		said = said[:200] + "…"
	}
	return said
}

// credentialWhere is where the login for u is set: the ssh agent for an
// ssh remote, else the credential helper git config names for its host,
// by its name only: a helper written as a shell line is "a shell line",
// since what it holds is never read (R6).
func credentialWhere(ctx context.Context, u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" || p.Scheme == "ssh" {
		return "the machine's ssh agent and keys"
	}
	kind := remoteURL()
	val, err := kind.Value(u)
	if err != nil {
		return "the machine's ssh agent and keys"
	}
	v := verb("config", append(words("config", "--get-urlmatch", "credential.helper"), gitrun.Slot(kind))...)
	v.Writes = true
	out, err := writeVerb(ctx, ShortTimeout(), os.TempDir(), v, nil, val)
	helper := strings.TrimSpace(string(out))
	switch {
	case err != nil || helper == "":
		return fmt.Sprintf("no git credential helper is set for %s (git config credential.helper)", p.Host)
	case strings.HasPrefix(helper, "!"):
		helper = "a shell line"
	default:
		helper, _, _ = strings.Cut(helper, " ")
	}
	return fmt.Sprintf("the machine's git credential helper (%s) for %s", helper, p.Host)
}
