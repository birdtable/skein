package github

// A tree's hosted proof, read through gh api, read only (spec.TreeProofs): the proved-tree-<tree>
// artifact test.yml's proved job uploads for a tree whose test, static and proof all passed, and
// then GitHub's own record of the run that uploaded it. The release's verdict reads the same
// two things, so a push of a tag runs nothing a drain's proof already holds.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.TreeProofs = Reader{}

// treeHash is a git tree as the artifact's name has it: forty hex characters.
var treeHash = regexp.MustCompile(`^[0-9a-f]{40}$`)

// proofWorkflow is the file whose run counts, and drainBranch the pull requests whose runs do,
// beside the merge queue's: what test.yml's verdict job holds a tag's proof to.
const (
	proofWorkflow = ".github/workflows/test.yml"
	drainBranch   = "drain-"
)

// HostedProof is spec.TreeProofs': the newest unexpired proved-tree-<tree> artifact whose run
// the forge records as repo's own proofWorkflow, from the merge queue or a pull request of a
// drain branch in repo itself, completed with success, on a commit whose tree is tree.
func (r Reader) HostedProof(ctx context.Context, repo, tree string) (spec.HostedProof, bool, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) {
		return spec.HostedProof{}, false, fmt.Errorf("%q is not a repo like owner/name", repo)
	}
	if !treeHash.MatchString(tree) {
		return spec.HostedProof{}, false, fmt.Errorf("%q is not a git tree: forty hex characters", tree)
	}
	what := repo + "'s proof of tree " + tree
	b, err := run(ctx, what, "api", "repos/"+repo+"/actions/artifacts?name=proved-tree-"+tree+"&per_page=100")
	if err != nil {
		return spec.HostedProof{}, false, err
	}
	var arts struct {
		Total     *int `json:"total_count"`
		Artifacts []struct {
			Name    string `json:"name"`
			Expired bool   `json:"expired"`
			Run     struct {
				ID int64 `json:"id"`
			} `json:"workflow_run"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal(b, &arts); err != nil || arts.Total == nil {
		return spec.HostedProof{}, false, fmt.Errorf("gh answered for %s with no artifact list", what)
	}
	if *arts.Total > len(arts.Artifacts) {
		return spec.HostedProof{}, false, fmt.Errorf("gh answered for %s with %d artifacts of %d", what, len(arts.Artifacts), *arts.Total)
	}
	for _, a := range arts.Artifacts {
		if a.Expired || a.Name != "proved-tree-"+tree || a.Run.ID <= 0 {
			continue
		}
		p, ok, err := provingRun(ctx, repo, tree, strconv.FormatInt(a.Run.ID, 10))
		if err != nil || ok {
			return p, ok, err
		}
	}
	return spec.HostedProof{}, false, nil
}

// provingRun is run id of repo as a proof of tree: ok when the forge's record of it passes every
// check the release's verdict makes, false when it fails one, an error when it could not be read.
func provingRun(ctx context.Context, repo, tree, id string) (spec.HostedProof, bool, error) {
	b, err := run(ctx, repo+"'s CI run "+id, "api", "repos/"+repo+"/actions/runs/"+id)
	if err != nil {
		return spec.HostedProof{}, false, err
	}
	var n struct {
		runNode
		Path    string `json:"path"`
		Event   string `json:"event"`
		HeadRep struct {
			Name string `json:"full_name"`
		} `json:"head_repository"`
		Repo struct {
			Name string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(b, &n); err != nil {
		return spec.HostedProof{}, false, fmt.Errorf("gh answered for %s's CI run %s with no run", repo, id)
	}
	r, err := n.run(repo)
	if err != nil {
		return spec.HostedProof{}, false, err
	}
	if r.ID != id || !strings.EqualFold(n.Repo.Name, repo) || r.Status != "completed" || r.Conclusion != "success" || n.Path != proofWorkflow {
		return spec.HostedProof{}, false, nil
	}
	switch {
	case n.Event == "merge_group":
	case n.Event == "pull_request" && strings.HasPrefix(n.Branch, drainBranch) && strings.EqualFold(n.HeadRep.Name, repo):
	default:
		return spec.HostedProof{}, false, nil
	}
	c, err := run(ctx, repo+"'s commit "+r.SHA, "api", "repos/"+repo+"/git/commits/"+r.SHA)
	if err != nil {
		return spec.HostedProof{}, false, err
	}
	var commit struct {
		SHA  string `json:"sha"`
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(c, &commit); err != nil || commit.Tree.SHA == "" || commit.SHA != r.SHA {
		return spec.HostedProof{}, false, fmt.Errorf("gh answered for %s's commit %s with no commit", repo, r.SHA)
	}
	if commit.Tree.SHA != tree {
		return spec.HostedProof{}, false, nil
	}
	return spec.HostedProof{Run: r, Commit: r.SHA}, true, nil
}
