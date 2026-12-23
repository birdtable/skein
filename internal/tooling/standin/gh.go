package standin

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

// alias is one repository's alias in a graphql query.
var alias = regexp.MustCompile(`(t[0-9]*): repository`)

// gh stands in for gh. It reaches no network: `gh api
// repos/<owner>/<repo>/issues/<n>` or `gh api repos/<owner>/<repo>` prints
// the file SKEIN_FAKE_GH_STATE names (an issue's or a repo's JSON), and ends
// 1 when there is none. `gh api graphql -f query=...` answers each alias t<n>
// of the query with that same issue; a query with no such alias,
// a repo's pull requests, is answered with the file as it is. Each call is a line in the file
// SKEIN_FAKE_GH_CALLS names, when it names one. With SKEIN_FAKE_GH_ROUTES
// set, every call is answered from that file instead (ghRoutes).
//
// skein asks every call with --include, so that is left out of what is
// matched and kept; a route's head is what gh would print for it.
func gh(s sys, args []string) (int, bool) {
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--include" })
	if routes := s.env("SKEIN_FAKE_GH_ROUTES"); routes != "" {
		return ghRoutes(s, routes, args)
	}
	if log := s.env("SKEIN_FAKE_GH_CALLS"); log != "" {
		two := append(append([]string{}, args...), "", "")[:2]
		if err := appendLine(log, join(two)); err != nil {
			return failed(s, err)
		}
	}
	if len(args) == 0 || args[0] != "api" {
		return say(s.errOut, 2, "fake gh: only api is faked, got: %s", join(args))
	}
	f := s.env("SKEIN_FAKE_GH_STATE")
	b, err := os.ReadFile(f) //nolint:gosec // G304: the file the test names
	if f == "" || err != nil {
		return say(s.errOut, 1, "gh: HTTP 404: Not Found")
	}
	if len(args) > 3 && args[1] == "graphql" && alias.MatchString(args[3]) {
		var items []string
		for _, m := range alias.FindAllStringSubmatch(args[3], -1) {
			items = append(items, `"`+m[1]+`":{"issueOrPullRequest":`+strings.TrimRight(string(b), "\n")+`}`)
		}
		return say(s.out, 0, "%s", `{"data":{`+strings.Join(items, ",")+`}}`)
	}
	_, _ = s.out.Write(b) //nolint:errcheck // a reader that stops early is its own test
	return 0, true
}

// ghRoute is one call's answer: what gh prints on each stream and ends with,
// and the file its stdin is kept in, when it names one. Head is the status
// line and the headers, printed before Out with the blank line that ends them.
type ghRoute struct {
	Head string `json:"head"`
	Out  string `json:"out"`
	Err  string `json:"err"`
	Code int    `json:"code"`
	Body string `json:"body"`
}

// ghRoutes answers a call from the JSON file routes, a ghRoute by the call's
// arguments joined by spaces, as GitHub would answer it; a call with no route
// ends 1, saying so. Each call's whole line is kept in SKEIN_FAKE_GH_CALLS,
// when it names a file, so a test reads what was asked, a write's path among
// it, and that nothing was.
func ghRoutes(s sys, routes string, args []string) (int, bool) {
	if log := s.env("SKEIN_FAKE_GH_CALLS"); log != "" {
		if err := appendLine(log, join(args)); err != nil {
			return failed(s, err)
		}
	}
	b, err := os.ReadFile(routes) //nolint:gosec // G304: the file the test names
	if err != nil {
		return failed(s, err)
	}
	var table map[string]ghRoute
	if err := json.Unmarshal(b, &table); err != nil {
		return failed(s, err)
	}
	r, ok := table[join(args)]
	if !ok {
		return say(s.errOut, 1, "gh: unexpected %s", join(args))
	}
	if r.Body != "" {
		in, err := io.ReadAll(s.in)
		if err == nil {
			err = os.WriteFile(r.Body, in, 0o600)
		}
		if err != nil {
			return failed(s, err)
		}
	}
	if r.Head != "" {
		_, _ = io.WriteString(s.out, r.Head+"\r\n\r\n") //nolint:errcheck // as below
	}
	if r.Out != "" {
		_, _ = io.WriteString(s.out, r.Out+"\n") //nolint:errcheck // a reader that stops early is its own test
	}
	if r.Err != "" {
		_, _ = io.WriteString(s.errOut, r.Err+"\n") //nolint:errcheck // a stderr that fails has no one to tell
	}
	return r.Code, true
}
