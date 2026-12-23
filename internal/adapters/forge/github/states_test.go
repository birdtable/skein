package github

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// A sweep's tickets are read in one gh call, however many there are,
// and a second read within sharedFor, by another process (this one's cache
// cleared), reads the file the first wrote and calls gh not at all.
//
// What it costs when this fails: every skein agent send spends a call a held
// note, and two fleets sending run the account's API budget to 0.
func TestManyTicketsAreOneCallAndTheNextProcessNone(t *testing.T) {
	fake := standin.Place(t, t.TempDir(), "gh")
	dir := t.TempDir()
	state, calls := filepath.Join(dir, "issue.json"), filepath.Join(dir, "calls")
	t.Setenv("SKEIN_GH", fake)
	t.Setenv("SKEIN_FAKE_GH_STATE", state)
	t.Setenv("SKEIN_FAKE_GH_CALLS", calls)
	if err := os.WriteFile(state, []byte(`{"state":"OPEN","milestone":{"title":"v0.3.0"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		b, _ := os.ReadFile(calls) // none yet is 0
		return strings.Count(string(b), "\n")
	}
	var list []string
	for i := range 10 {
		list = append(list, fmt.Sprintf("acme/shop#%d", 100+i), fmt.Sprintf("acme/site#%d", i+1))
	}
	clear(cache)
	got, err := Reader{StateDir: filepath.Join(dir, "state")}.States(context.Background(), list)
	if err != nil || len(got) != 20 || got["acme/site#3"] != "open|v0.3.0" || count() != 1 {
		t.Fatalf("20 tickets in two repos: %d read, %v, %d calls", len(got), err, count())
	}
	clear(cache) // the next skein agent send is a new process
	got, err = Reader{StateDir: filepath.Join(dir, "state")}.States(context.Background(), list[:5])
	if err != nil || len(got) != 5 || count() != 1 {
		t.Errorf("within 5 minutes, another process: %d read, %v, %d calls in all, want 1", len(got), err, count())
	}
}

// R8: gh api graphql is a POST, so the forge lets it through only as one
// query: never a mutation or a subscription, and never with another flag.
//
// What it costs when this fails: the one write route GraphQL opens, a
// mutation, runs through the forge that only reads.
func TestAGraphQLCallIsOnlyAQuery(t *testing.T) {
	t.Parallel()
	for args, ok := range map[string]bool{
		`api graphql -f query=query { t0: repository(owner: "a", name: "b") { id } }`:  true,
		`api graphql -f query={ viewer { login } }`:                                    true,
		`api graphql -f query=mutation { closeIssue(input: {}) { clientMutationId } }`: false,
		`api graphql -f query=query { a } mutation { b }`:                              false,
		`api graphql -f query=subscription { x }`:                                      false,
		`api graphql -F query=query { a }`:                                             false,
	} {
		fields := strings.SplitN(args, " ", 4)
		if why := readOnly(fields); (why == "") != ok {
			t.Errorf("%s: %q", args, why)
		}
	}
	if why := readOnly([]string{"api", "graphql", "-f", "query=query { a }", "-X", "POST"}); why == "" {
		t.Error("a query with a flag beside it passed")
	}
}
