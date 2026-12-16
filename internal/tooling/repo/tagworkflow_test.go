package repo

import (
	"regexp"
	"strings"
	"testing"
)

// tag.yml is a thin caller of birdtable/ci's tag-push.yml: a run a person starts naming the tag and the
// commit, from main, and nothing else. The tag is made by the Taskfile's release-tag, in a clone of the
// commit, under a token that reads; tag-push.yml's push job alone writes, and refuses a tag the remote
// has. The call grants pull-requests: write as well, which tag-push.yml's records-pr job asks for, and
// names no records, so that job never runs. It makes an annotated tag (release.yml's guard refuses a
// lightweight one), never moves one, and holds no job or step of its own.
//
// What it costs when this fails: a tag run that never starts, a lightweight tag that release.yml's
// guard refuses, a tag on a commit main does not hold, a version tag moved after the proxy has seen
// it, or a write token under code of the tree.
func TestTheTagWorkflowIsACallerOfTagPushAndTheTaskMakesTheAnnotatedTag(t *testing.T) {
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
	job := strings.Join(jobs["tag"], "\n")
	if !strings.Contains(wf, "\npermissions:\n  contents: read\n") {
		t.Error("tag.yml's token is not contents: read at the top")
	}
	// GitHub holds each job of tag-push.yml to what the call grants before the run starts, its
	// records-pr job's pull-requests: write too, though that job runs only for records: a call
	// granting contents: write alone never starts (its first run, a startup failure).
	if n := strings.Count(does, ": write"); n != 2 || !strings.Contains(job, "\n    permissions:\n      contents: write\n      pull-requests: write\n") {
		t.Errorf("tag.yml holds %d write permissions, want contents: write and pull-requests: write on the tag job alone", n)
	}
	if strings.Contains(does, "records:") {
		t.Error("tag.yml names records: tag-push.yml's records-pr would open a pull request")
	}
	if !regexp.MustCompile(`(?m)^    uses: birdtable/ci/\.github/workflows/tag-push\.yml@[0-9a-f]{40} # main$`).MatchString(job) {
		t.Error("tag.yml's job does not call tag-push.yml pinned at a full commit")
	}
	for _, bad := range []string{"steps:", "secrets.", "git push", "actions/checkout", "--force"} {
		if strings.Contains(does, bad) {
			t.Errorf("tag.yml holds %q", bad)
		}
	}
	for _, want := range []string{
		"github.ref == 'refs/heads/main'",
		"release-tag",
		"source: ${{ inputs.sha }}",
		"TAG=${{ inputs.tag }}",
		"SHA=${{ inputs.sha }}",
	} {
		if !strings.Contains(does, want) {
			t.Errorf("tag.yml does not hold %q", want)
		}
	}
	// the task refuses before it makes anything, and makes an annotated tag
	tf := readRepoFile(t, "Taskfile.yml")
	i := strings.Index(tf, "\n  release-tag:\n")
	if i < 0 {
		t.Fatal("Taskfile.yml has no release-tag task")
	}
	task := tf[i:]
	iTag := strings.Index(task, "tag -a '{{.TAG}}'")
	if iTag < 0 {
		t.Fatal("release-tag does not make an annotated tag (git tag -a)")
	}
	for _, want := range []string{
		`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?(-ci-test)?$`,
		`^[0-9a-f]{40}$`,
		`git merge-base --is-ancestor '{{.SHA}}' origin/main`,
	} {
		if j := strings.Index(task, want); j < 0 || j > iTag {
			t.Errorf("release-tag does not check %q before it makes the tag", want)
		}
	}
	// tag-push.yml installs the task runner from this file, as a release binary
	if !regexp.MustCompile(`(?m)^task linux amd64 [0-9a-f]{64} https://\S+$`).MatchString(readRepoFile(t, "tools.lock")) {
		t.Error("tools.lock has no 'task linux amd64 <sha256> <https url>' line, which tag-push.yml reads")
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
