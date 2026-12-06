package standin

import (
	"os"
	"regexp"
	"strings"
)

// alias is one repository's alias in a graphql query.
var alias = regexp.MustCompile(`(t[0-9]*): repository`)

// gh stands in for gh. It reaches no network: `gh api
// repos/<owner>/<repo>/issues/<n>` or `gh api repos/<owner>/<repo>` prints
// the file SKEIN_FAKE_GH_STATE names (an issue's or a repo's JSON), and ends
// 1 when there is none. `gh api graphql -f query=...` answers each alias t<n>
// of the query with that same issue (#4013); a query with no such alias,
// a repo's pull requests (#4209), is answered with the file as it is. Each call is a line in the file
// SKEIN_FAKE_GH_CALLS names, when it names one.
func gh(s sys, args []string) (int, bool) {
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
