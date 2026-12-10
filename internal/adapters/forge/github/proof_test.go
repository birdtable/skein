package github

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

const (
	proofTree = "4444444444444444444444444444444444444444"
	proofRun  = `{"id":9,"name":"test","head_branch":"drain-1","head_sha":"` + headSHA + `","status":"completed","conclusion":"success","event":"pull_request","path":".github/workflows/test.yml","html_url":"https://ci.example.com/9","created_at":"2026-12-09T10:00:00Z","updated_at":"2026-12-09T10:30:00Z","repository":{"full_name":"acme/hq"},"head_repository":{"full_name":"acme/hq"}}`
	proofArts = `{"total_count":1,"artifacts":[{"name":"proved-tree-` + proofTree + `","expired":false,"workflow_run":{"id":9}}]}`
)

// proofForge is a gh that answers for acme/hq with arts as the artifacts of proofTree, run as run 9
// and tree as the tree of commit headSHA, and keeps each call in the file it returns.
func proofForge(t *testing.T, arts, run, tree string) (calls string) {
	t.Helper()
	dir := isolate.TempDir(t)
	calls = filepath.Join(dir, "calls")
	routes := map[string]ghAnswer{
		"api repos/acme/hq/actions/artifacts?name=proved-tree-" + proofTree + "&per_page=100": {Out: arts},
		"api repos/acme/hq/actions/runs/9":         {Out: run},
		"api repos/acme/hq/git/commits/" + headSHA: {Out: `{"sha":"` + headSHA + `","tree":{"sha":"` + tree + `"}}`},
	}
	b, err := json.Marshal(routes)
	if err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(dir, "routes.json")
	if err := os.WriteFile(table, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_GH", standin.Place(t, dir, "gh"))
	t.Setenv("SKEIN_FAKE_GH_ROUTES", table)
	t.Setenv("SKEIN_FAKE_GH_CALLS", calls)
	return calls
}

// A tree is proved hosted only by the proved-tree artifact of a run the forge records as the repo's
// own test workflow, from a drain's pull request or the merge queue, completed with success, on a
// commit whose tree is that tree. An artifact that is expired, a run of another workflow, event or
// branch, one that failed, or a commit of another tree proves nothing; a read gh could not make is
// an error, never a no (R5).
//
// What it costs when this fails: a tag's push skips the full tier on a tree no green drain proof
// holds, or runs it again on one that has.
func TestHostedProof(t *testing.T) { //nolint:paralleltest // serial: the fake gh is named through t.Setenv
	ctx := context.Background()
	swap := func(from, to string) string { return strings.Replace(proofRun, from, to, 1) }
	for _, c := range []struct {
		name, arts, run, tree string
		ok, fails             bool
	}{
		{"a green drain run on the tree", proofArts, proofRun, proofTree, true, false},
		{"a merge queue run", proofArts, swap(`"event":"pull_request"`, `"event":"merge_group"`), proofTree, true, false},
		{"no artifact", `{"total_count":0,"artifacts":[]}`, proofRun, proofTree, false, false},
		{"an expired artifact", strings.Replace(proofArts, `"expired":false`, `"expired":true`, 1), proofRun, proofTree, false, false},
		{"another workflow", proofArts, swap("test.yml", "other.yml"), proofTree, false, false},
		{"a run that failed", proofArts, swap(`"conclusion":"success"`, `"conclusion":"failure"`), proofTree, false, false},
		{"a run still going", proofArts, swap(`"status":"completed"`, `"status":"in_progress"`), proofTree, false, false},
		{"a pull request that is not a drain's", proofArts, swap(`"head_branch":"drain-1"`, `"head_branch":"fix-1"`), proofTree, false, false},
		{"a push event", proofArts, swap(`"event":"pull_request"`, `"event":"push"`), proofTree, false, false},
		{"a fork's drain branch", proofArts, swap(`"head_repository":{"full_name":"acme/hq"}`, `"head_repository":{"full_name":"mallory/hq"}`), proofTree, false, false},
		{"a run of another repo", proofArts, swap(`"repository":{"full_name":"acme/hq"}`, `"repository":{"full_name":"acme/other"}`), proofTree, false, false},
		{"a commit of another tree", proofArts, proofRun, "5555555555555555555555555555555555555555", false, false},
		{"artifacts cut short", `{"total_count":3,"artifacts":[]}`, proofRun, proofTree, false, true},
		{"an answer with no list", `{}`, proofRun, proofTree, false, true},
		{"a run that is not JSON", proofArts, `<html>`, proofTree, false, true},
	} {
		proofForge(t, c.arts, c.run, c.tree)
		p, ok, err := Reader{}.HostedProof(ctx, "acme/hq", proofTree)
		if ok != c.ok || (err != nil) != c.fails {
			t.Errorf("%s: read as %+v %v %v", c.name, p, ok, err)
		}
		if ok && (p.Run.ID != "9" || p.Commit != headSHA) {
			t.Errorf("%s: proof %+v", c.name, p)
		}
	}
	fakeGh(t, "")
	if _, ok, err := (Reader{}).HostedProof(ctx, "acme/hq", proofTree); ok || err == nil {
		t.Errorf("gh failed: %v %v", ok, err)
	}
	for _, c := range [][2]string{{"not a repo", proofTree}, {"acme/hq", "abc1234"}, {"acme/hq", strings.ToUpper(proofTree)}, {"acme/hq", proofTree + "&x=1"}} {
		if _, ok, err := (Reader{}).HostedProof(ctx, c[0], c[1]); ok || err == nil {
			t.Errorf("%q %q was read", c[0], c[1])
		}
	}
}

// A proof is read, never made: gh is asked only through api GETs.
//
// What it costs when this fails: a read of the forge changes it.
func TestHostedProofOnlyReads(t *testing.T) { //nolint:paralleltest // serial: the fake gh is named through t.Setenv
	calls := proofForge(t, proofArts, proofRun, proofTree)
	if _, ok, err := (Reader{}).HostedProof(context.Background(), "acme/hq", proofTree); !ok || err != nil {
		t.Fatal(ok, err)
	}
	b, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(l, "api repos/acme/hq/") || strings.Contains(l, " -X ") {
			t.Errorf("a call that is not a read: %q", l)
		}
	}
}
