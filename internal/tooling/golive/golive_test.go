package golive

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// The check reds on the private name in the page or on a later page of the timeline, passes
// without it, refuses what it could not read, sends no credential and never prints the name.
//
// What it costs when this fails: a private repository's name stays on a public issue and the
// check says it does not.
func TestTheOneWayLinkCheckReadsEveryPageSignedOut(t *testing.T) {
	t.Parallel()
	const private = "acme/Hidden"
	for _, c := range []struct {
		name, page, first, second string
		status, want              int
	}{
		{name: "absent", page: "/acme/tidy/issues/7", first: "[]", second: "[]", status: 200, want: 0},
		{name: "on the page", page: "/acme/tidy/issues/7 acme/hidden", first: "[]", second: "[]", status: 200, want: 1},
		{name: "on the timeline's second page", page: "/acme/tidy/issues/7", first: "[]", second: `[{"repo":"acme/hidden"}]`, status: 200, want: 1},
		{name: "another page answers", page: "sign in", first: "[]", second: "[]", status: 200, want: 2},
		{name: "rate limited", page: "/acme/tidy/issues/7", first: "[]", second: "[]", status: 403, want: 2},
		{name: "the timeline is no list", page: "/acme/tidy/issues/7", first: "{}", second: "[]", status: 200, want: 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var url string
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Error("the check sent a credential")
				}
				switch {
				case !strings.HasPrefix(r.URL.Path, "/repos/"):
					_, _ = w.Write([]byte(c.page))
				case r.URL.Query().Get("page") == "2":
					_, _ = w.Write([]byte(c.second))
				default:
					w.Header().Set("Link", "<"+url+r.URL.Path+`?page=2>; rel="next"`)
					w.WriteHeader(c.status)
					_, _ = w.Write([]byte(c.first))
				}
			}))
			defer s.Close()
			url = s.URL
			var out, errs strings.Builder
			got := Run(t.Context(), Hosts{Web: s.URL, API: s.URL}, []string{"acme/tidy", "7"}, private, &out, &errs)
			if got != c.want {
				t.Errorf("exit %d, want %d: %s%s", got, c.want, out.String(), errs.String())
			}
			if said := strings.ToLower(out.String() + errs.String()); strings.Contains(said, "hidden") {
				t.Errorf("the check printed the private name: %s", said)
			}
		})
	}
}
