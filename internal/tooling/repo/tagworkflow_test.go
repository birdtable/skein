package repo

import (
	"regexp"
	"strings"
	"testing"
)

// tag.yml makes the release's annotated tag through the GitHub API, on the commit a proven drain
// landed as: a tag object, then the ref that names it, read back; never a push from a Mac. It is
// started by hand, runs from main, takes no action and checks nothing out, so no code of the
// tree runs under its one write token, and it moves no tag that exists.
//
// What it costs when this fails: a lightweight tag that release.yml's guard refuses, a tag on a
// commit main does not hold, a version tag moved after the proxy has seen it, or a token that
// creates refs under code from a pull request.
func TestTheTagWorkflowMakesAnAnnotatedTagThroughTheAPIAndNothingElse(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/tag.yml")
	var code []string
	for l := range strings.SplitSeq(wf, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			code = append(code, l)
		}
	}
	does := strings.Join(code, "\n")

	if got := ciTriggers(wf); len(got) != 1 || got[0] != "workflow_dispatch" {
		t.Errorf("tag.yml starts on %v, want workflow_dispatch alone", got)
	}
	jobs := ciJobs(wf)
	if len(jobs) != 1 || jobs["tag"] == nil {
		t.Fatalf("tag.yml's jobs are %d, want tag alone", len(jobs))
	}
	if !strings.Contains(wf, "\npermissions:\n  contents: read\n") {
		t.Error("tag.yml's token is not contents: read at the top")
	}
	if n := strings.Count(does, ": write"); n != 1 || !strings.Contains(strings.Join(jobs["tag"], "\n"), "\n      contents: write") {
		t.Errorf("tag.yml holds %d write permissions, want contents: write on the tag job alone", n)
	}
	for _, bad := range []string{"uses:", "secrets.", "pull_request", "git push", "git tag", "actions/checkout", "--force", "-X PATCH", "-X DELETE"} {
		if strings.Contains(does, bad) {
			t.Errorf("tag.yml holds %q", bad)
		}
	}
	// the annotated tag object first, then the ref naming it, and the ref read back
	iObj := strings.Index(does, `-X POST "repos/$REPO/git/tags"`)
	iRef := strings.Index(does, `-X POST "repos/$REPO/git/refs"`)
	if iObj < 0 || iRef < iObj {
		t.Error("tag.yml does not make the tag object (git/tags) before the ref (git/refs)")
	}
	if !strings.Contains(does, `[[ "$kind" == tag && "$ref_obj" == "$obj" ]]`) {
		t.Error("tag.yml does not read back that the ref names an annotated tag")
	}
	// every refusal comes before anything is created
	for _, want := range []string{
		`[[ "$RUN_REF" == refs/heads/main ]]`,
		`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?(-ci-test)?$`,
		`^[0-9a-f]{40}$`,
		`compare/$SHA...main`,
		`git/ref/tags/$TAG`,
	} {
		i := strings.Index(does, want)
		if i < 0 || i > iObj {
			t.Errorf("tag.yml does not check %q before it creates the tag", want)
		}
	}
	if !regexp.MustCompile(`(?m)^\s+group: tag-\$\{\{ inputs\.tag \}\}$`).MatchString(wf) {
		t.Error("tag.yml's concurrency is not one group a tag")
	}
}

// The docs say the tag is made by the tag workflow, not pushed: a page that still tells a person
// to push it would have them make a tag the ruleset refuses.
func TestTheReleaseDocsTellAPersonToMakeTheTagByTheWorkflow(t *testing.T) {
	t.Parallel()
	for _, f := range []string{"docs/releasing.md", "AGENTS.md"} {
		doc := readRepoFile(t, f)
		if !strings.Contains(doc, "tag.yml") {
			t.Errorf("%s does not name tag.yml", f)
		}
		if strings.Contains(doc, "git push origin vX.Y.Z") || strings.Contains(doc, "and pushes it, which starts no build") {
			t.Errorf("%s still has a person push the tag", f)
		}
	}
	if !strings.Contains(readRepoFile(t, "docs/releasing.md"), "-ci-test") {
		t.Error("docs/releasing.md does not name the test tag as the gate")
	}
}
