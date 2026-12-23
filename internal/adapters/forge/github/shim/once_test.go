package shim

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// Try gives gh the text on its stdin and keeps both of its streams and its exit, and says
// which failure is GitHub's refusal for a limit: its secondary limit's words, those of a
// create sent too quickly and the hour's, and no other.
//
// What it costs when this fails: a comment GitHub refused is lost, or one it refused for
// good is sent again.
func TestTryKeepsWhatGhSaidAndKnowsALimitsRefusal(t *testing.T) { //nolint:paralleltest // serial: it names the fake gh in the environment
	dir := isolate.TempDir(t)
	in, table := filepath.Join(dir, "in"), filepath.Join(dir, "routes.json")
	type route struct {
		Out  string `json:"out"`
		Err  string `json:"err"`
		Code int    `json:"code"`
		Body string `json:"body"`
	}
	b, err := json.Marshal(map[string]route{
		"pr comment 1 -F -": {Out: "https://example.com/1", Body: in},
		"pr comment 2 -b x": {Err: "GraphQL: You have exceeded a secondary rate limit (addComment)", Code: 1},
		"pr comment 3 -b x": {Err: "GraphQL: API rate limit already exceeded for user ID 1", Code: 1},
		"pr comment 4 -b x": {Err: "GraphQL: was submitted too quickly (addComment)", Code: 1},
		"pr comment 5 -b x": {Err: "GraphQL: Could not resolve to a PullRequest", Code: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(table, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_GH", standin.Place(t, isolate.TempDir(t), "gh"))
	t.Setenv("SKEIN_FAKE_GH_ROUTES", table)

	got, err := CLI{}.Try(t.Context(), []string{"pr", "comment", "1", "-F", "-"}, []byte("the text"), time.Minute)
	if err != nil || got.Code != 0 || got.Refused || strings.TrimSpace(string(got.Out)) != "https://example.com/1" {
		t.Fatalf("a create that went through = %+v, %v", got, err)
	}
	if text, err := os.ReadFile(in); err != nil || string(text) != "the text" {
		t.Errorf("gh read %q, %v on its stdin", text, err)
	}
	for pr, refused := range map[string]bool{"2": true, "3": true, "4": true, "5": false} {
		got, err := CLI{}.Try(t.Context(), []string{"pr", "comment", pr, "-b", "x"}, nil, time.Minute)
		if err != nil || got.Code != 1 || got.Refused != refused || len(got.Err) == 0 {
			t.Errorf("%s: refused %v, exit %d, %q, %v; want refused %v and gh's own words", pr, got.Refused, got.Code, got.Err, err, refused)
		}
	}
}
