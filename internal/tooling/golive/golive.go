// Package golive is the one-way link check (#3576), run by a person: a
// signed-out reader of a public issue must not see the name of a private repository that
// mentions it. It reads the issue's page and its timeline with no token and no cookie, so what
// it gets is what a stranger gets. It runs by hand on a person's machine, never in CI: the
// private name comes from the environment, and a public run's log would publish it.
//
//	SKEIN_PRIVATE_REPO=<owner>/<name> go run ./internal/tooling/golive/cmd/golive <owner>/<name> <issue>
//
// It exits 0 when the name is absent, 1 when it shows and 2 when something could not be read.
// It never prints the private name.
package golive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/adapters/forge/github"
)

// Hosts are where the page and the API are read.
type Hosts struct{ Web, API string }

// say writes one line of the verdict.
func say(w io.Writer, format string, a ...any) {
	fmt.Fprintf(w, format+"\n", a...) //nolint:errcheck // the exit code carries the verdict
}

// Run checks the issue args names for the private repository's name and returns the exit code.
func Run(ctx context.Context, h Hosts, args []string, private string, out, errs io.Writer) int {
	repoShape := regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	if len(args) != 2 || !repoShape.MatchString(args[0]) || !repoShape.MatchString(private) {
		say(errs, "usage: SKEIN_PRIVATE_REPO=<owner>/<name> golive <owner>/<name> <issue>")
		return 2
	}
	n, err := strconv.Atoi(args[1])
	if err != nil || n < 1 {
		say(errs, "golive: the issue is not a number")
		return 2
	}
	found, read, err := look(ctx, h, args[0], n, strings.ToLower(private))
	if len(found) > 0 {
		say(out, "RED: a signed-out reader sees the private name in: %s", strings.Join(found, ", "))
		return 1
	}
	if err != nil {
		say(errs, "golive: not checked: %v", err)
		return 2
	}
	say(out, "ok: the private name is in none of the %d answers a signed-out reader got", read)
	return 0
}

// look reads the issue's page and every page of its timeline, and says which hold name.
func look(ctx context.Context, h Hosts, repo string, n int, name string) (found []string, read int, err error) {
	at := fmt.Sprintf("/%s/issues/%d", repo, n)
	page, _, err := github.SignedOut(ctx, h.Web+at)
	if err != nil {
		return nil, 0, fmt.Errorf("the issue's page: %w", err)
	}
	if strings.Contains(strings.ToLower(page), name) {
		found = append(found, "the issue's page")
	}
	// a sign-in page or an empty answer would hold no name and prove nothing
	if !strings.Contains(page, at) {
		return found, 0, errors.New("the page read does not name the issue")
	}
	read = 1
	next := fmt.Sprintf("%s/repos/%s/issues/%d/timeline?per_page=100", h.API, repo, n)
	for next != "" {
		body, link, err := github.SignedOut(ctx, next)
		if err != nil {
			return found, read, fmt.Errorf("the timeline: %w", err)
		}
		var events []json.RawMessage
		if err := json.Unmarshal([]byte(body), &events); err != nil {
			return found, read, fmt.Errorf("the timeline is not a list: %w", err)
		}
		if strings.Contains(strings.ToLower(body), name) {
			found = append(found, "the timeline")
		}
		read++
		next = ""
		if m := regexp.MustCompile(`<([^>]+)>;\s*rel="next"`).FindStringSubmatch(link); m != nil && strings.HasPrefix(m[1], h.API+"/") {
			next = m[1]
		}
	}
	return found, read, nil
}
