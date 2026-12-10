package repo

import (
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// ciWorkflows are the public repo's workflows beside the release (#3574): the test cycle, the long
// runs, the org's public-text check, the module's first fetch a person starts (#3575), and the
// canary's install a person starts (#3576).
func ciWorkflows() []string {
	return []string{"test.yml", "long-runs.yml", "public-text.yml", "module.yml", "go-live.yml", "flake-hunt.yml"}
}

// ciRunners are the standard runners the workflows may name, free on a public repo. skein-engine
// is built with cgo, for DuckDB's library, so its dry run builds on each system's own: ubuntu's arm runner, and
// macOS 15, the release's own.
func ciRunners() []string {
	return []string{"ubuntu-latest", "windows-latest", "macos-latest", "macos-26-intel", "ubuntu-24.04-arm", "macos-15"}
}

// ciGuards are the openings a job's if may take in each workflow, so a private repo starts none:
// the repo's own visibility, and for a night's run, whose event carries no repository, the NIGHTLY
// variable docs/repo-settings.md sets.
func ciGuards(name string) []string {
	if name == "long-runs.yml" {
		return []string{
			"if: ${{ (github.event_name == 'schedule' && vars.NIGHTLY == 'on') || (github.event_name == 'workflow_dispatch' && !github.event.repository.private) }}",
			"if: ${{ always() && github.event_name == 'schedule' && vars.NIGHTLY == 'on' }}",
		}
	}
	return []string{"if: ${{ !github.event.repository.private }}", "if: ${{ !github.event.repository.private && "}
}

// ciJobs is each job of the workflow wf by its name, as the lines of its block.
func ciJobs(wf string) map[string][]string {
	jobs := map[string][]string{}
	head := regexp.MustCompile(`^  ([\w-]+):$`)
	in, cur := false, ""
	for l := range strings.SplitSeq(wf, "\n") {
		switch {
		case l == "jobs:":
			in = true
		case in && head.MatchString(l):
			cur = head.FindStringSubmatch(l)[1]
			jobs[cur] = nil
		case in && cur != "" && strings.HasPrefix(l, "    "):
			jobs[cur] = append(jobs[cur], l)
		}
	}
	return jobs
}

// ciKey is the value of the job's own key (four spaces in), or "".
func ciKey(job []string, key string) string {
	for _, l := range job {
		if v, ok := strings.CutPrefix(l, "    "+key+": "); ok {
			return v
		}
	}
	return ""
}

// The public repo's CI runs nothing while the repo is private, holds no secret, writes only where
// the nightly reports, keeps no credential and no cache, pins every action to a full sha, and runs
// on standard runners alone (#3574); public-text.yml never
// runs under pull_request_target.
//
// What it costs when this fails: a private repo starts a job against the operator's ruling, a
// moved tag of an action runs with the repo's token, or a pull request's code reads a credential
// the checkout left behind.
func TestTheCIWorkflowsRunOnlyInPublicAndHoldNothing(t *testing.T) {
	t.Parallel()
	for _, name := range ciWorkflows() {
		holdCIWorkflow(t, name, readRepoFile(t, ".github/workflows/"+name))
	}
}

// holdCIWorkflow reports each way the workflow wf, called name, breaks the rules above.
func holdCIWorkflow(t *testing.T, name, wf string) {
	t.Helper()
	if !strings.Contains(wf, "\npermissions:\n  contents: read\n") {
		t.Errorf("%s: the token is not contents: read", name)
	}
	// what the workflow does, without its comments, which may name what it never does
	var code []string
	for l := range strings.SplitSeq(wf, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			code = append(code, l)
		}
	}
	does := strings.Join(code, "\n")
	for _, bad := range []string{"secrets.", "pull_request_target", "cache: true"} {
		if strings.Contains(does, bad) {
			t.Errorf("%s holds %q", name, bad)
		}
	}
	jobs := ciJobs(wf)
	if len(jobs) == 0 {
		t.Errorf("%s: no job", name)
	}
	for job, lines := range jobs {
		holdCIJob(t, name, job, lines)
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*(\S+)`).FindAllStringSubmatch(wf, -1) {
		// birdtable/ci's shared workflows are the one call taken at main, as its pages write them.
		if !regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40}$`).MatchString(m[1]) && !strings.HasPrefix(m[1], "./.github/actions/") &&
			!regexp.MustCompile(`^birdtable/ci/\.github/workflows/[\w-]+\.yml@main$`).MatchString(m[1]) {
			t.Errorf("%s: an action not pinned to a full sha: %s", name, m[1])
		}
	}
	// each key on a line of its own, so setup-node's package-manager-cache is not counted as setup-go's
	for want, key := range map[string]string{"actions/checkout@": "persist-credentials: false", "actions/setup-go@": "cache: false", "actions/setup-node@": "package-manager-cache: false"} {
		if strings.Count(wf, "uses: "+want) != len(regexp.MustCompile(`(?m)^\s+`+key+`$`).FindAllString(wf, -1)) {
			t.Errorf("%s: each %s step does not set %s", name, strings.TrimSuffix(want, "@"), key)
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*runs-on:\s*(.+)$`).FindAllStringSubmatch(wf, -1) {
		if m[1] != "${{ matrix.os }}" && !slices.Contains(ciRunners(), m[1]) {
			t.Errorf("%s: runs on %s, not a standard runner", name, m[1])
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*os: \[(.+)\]$`).FindAllStringSubmatch(wf, -1) {
		for r := range strings.SplitSeq(m[1], ", ") {
			if !slices.Contains(ciRunners(), r) {
				t.Errorf("%s: a matrix runs on %s, not a standard runner", name, r)
			}
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*- \{.*\bos: ([\w.-]+)\}$`).FindAllStringSubmatch(wf, -1) {
		if !slices.Contains(ciRunners(), m[1]) {
			t.Errorf("%s: a matrix entry runs on %s, not a standard runner", name, m[1])
		}
	}
}

// holdCIJob reports a job of the workflow called name that does not open with its guard, or that
// writes anything but the nightly's issue (report) and its schedule (keeper).
func holdCIJob(t *testing.T, name, job string, lines []string) {
	t.Helper()
	if len(lines) == 0 || !slices.ContainsFunc(ciGuards(name), func(g string) bool {
		return strings.HasPrefix(strings.TrimSpace(lines[0]), g)
	}) {
		t.Errorf("%s: job %s does not open with one of %q", name, job, ciGuards(name))
	}
	for _, l := range lines {
		if !strings.HasSuffix(l, ": write") {
			continue
		}
		w := strings.TrimSpace(l)
		nightly := name == "long-runs.yml" && (job == "report" && w == "issues: write" || job == "keeper" && w == "actions: write")
		if !nightly {
			t.Errorf("%s: job %s holds %s", name, job, w)
		}
	}
}

// test.yml is the stage plan's drain, main and tag (#3574): a drain's pull request, the merge
// queue and a pull request labelled ci:full run test and static on ubuntu, the race detector on
// the race list alone, and proof, and proved records a drain's tree; main's push runs only the
// cache job, and a tag's only verdict, which reads the record; macOS runs in one job and race on
// every package, each only on its label, and ci:full never runs macOS. A pull request's run starts when it is labelled, marked
// ready or pushed to, never on an open.
//
// What it costs when this fails: a ci:full head is proved only after its label is given again,
// every opened draft fills the Actions list with a run that skips itself,
// every pull request waits on Windows and macOS runners and every
// package under race, a push to main tests the tree its drain already proved, or main gets a tree
// nothing proved and nothing says so.
func TestTheTestWorkflowRunsEachStageWhereItFindsSomething(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/test.yml")
	on := wf[strings.Index(wf, "\non:\n"):strings.Index(wf, "\nconcurrency:")]
	for _, want := range []string{"types: [labeled, ready_for_review, synchronize]", "merge_group:", "branches: [main]", "tags: ['v*']"} {
		if !strings.Contains(on, want) {
			t.Errorf("test.yml's triggers lack %q:\n%s", want, on)
		}
	}
	if strings.Contains(on, "workflow_dispatch") {
		t.Error("test.yml runs by hand: the runs by hand are a pull request's labels and long-runs.yml")
	}
	jobs := ciJobs(wf)
	for job, want := range map[string]string{
		"changes":        "contains(github.event.pull_request.labels.*.name, 'ci:full') || (startsWith(github.head_ref, 'drain-') && github.event.pull_request.draft != true && github.event.action != 'synchronize')",
		"test":           "needs.changes.outputs.test == 'true'",
		"go-test":        "needs.changes.outputs.test == 'true'",
		"race":           "needs.changes.outputs.test == 'true'",
		"race-part":      "needs.changes.outputs.test == 'true'",
		"proof-build":    "startsWith(github.head_ref, 'drain-')",
		"proof-page":     "startsWith(github.head_ref, 'drain-')",
		"proof-linked":   "startsWith(github.head_ref, 'drain-')",
		"static":         "needs.changes.outputs.static == 'true'",
		"static-domain":  "needs.changes.outputs.static == 'true'",
		"static-modules": "needs.changes.outputs.full == 'true'",
		"docs":           "needs.changes.outputs.docs == 'true'",
		"proof":          "startsWith(github.head_ref, 'drain-')",
		"proved":         "startsWith(github.head_ref, 'drain-')",
		"verdict":        "github.event_name == 'push' && startsWith(github.ref, 'refs/tags/')",
		"os":             "'ci:os'",
		"os-shard":       "'ci:os'",
		"race-all":       "'ci:race-all'",
	} {
		lines, ok := jobs[job]
		if !ok {
			t.Errorf("test.yml has no job %s", job)
			continue
		}
		if !strings.Contains(ciKey(lines, "if"), want) {
			t.Errorf("test.yml's job %s does not run on %s: %s", job, want, ciKey(lines, "if"))
		}
		if job != "os-shard" && ciKey(lines, "runs-on") != "ubuntu-latest" {
			t.Errorf("test.yml's job %s is not ubuntu's alone: %s", job, ciKey(lines, "runs-on"))
		}
	}
	// A drain is proven on Linux: macOS takes a runner only by a label, and every night.
	for _, job := range []string{"os", "os-shard"} {
		if cond := ciKey(jobs[job], "if"); strings.Contains(cond, "needs.changes.outputs.") || strings.Contains(cond, "head_ref") {
			t.Errorf("test.yml's job %s runs on more than a label: %s", job, cond)
		}
	}
	for _, job := range []string{"go-test", "race-part", "static-domain", "static-modules", "docs", "os-shard"} {
		if ciKey(jobs[job], "needs") != "[changes]" {
			t.Errorf("test.yml's job %s does not wait on changes", job)
		}
	}
	if !strings.Contains(ciKey(jobs["proof"], "if"), "'ci:full'") {
		t.Error("test.yml's job proof does not run on ci:full")
	}
	// race over every package is too slow for ci:full, whose race jobs hold the race list
	if cond := ciKey(jobs["race-all"], "if"); strings.Contains(cond, "'ci:full'") {
		t.Errorf("test.yml's job race-all runs on ci:full: %s", cond)
	}
	// ci:full is the Linux whole tree: macOS is asked for by its own label
	for _, job := range []string{"os", "os-shard"} {
		if cond := ciKey(jobs[job], "if"); strings.Contains(cond, "'ci:full'") {
			t.Errorf("test.yml's job %s runs on ci:full, which is Linux alone: %s", job, cond)
		}
	}
	// os stands for the macOS job as test does for the Linux shards: it runs when that fails.
	if ciKey(jobs["os"], "needs") != "[changes, os-shard]" || !strings.Contains(ciKey(jobs["os"], "if"), "!cancelled()") {
		t.Error("test.yml's os job does not stand for the macOS job, whatever it ends in")
	}
	// macOS is one job over every package: four runners for one drain held the org's queue
	if mac := strings.Join(jobs["os-shard"], "\n"); strings.Contains(mac, "matrix") || !strings.Contains(mac, "go test -count=1 -timeout 20m ./...") {
		t.Error("test.yml's macOS run is not one job over every package")
	}
	if osJob := strings.Join(jobs["os-shard"], "\n"); ciKey(jobs["os-shard"], "runs-on") != "macos-latest" || strings.Contains(osJob, "windows") {
		t.Error("test.yml's os job does not run on macOS alone: Windows is WSL's, as Linux (docs/wsl.md)")
	}
	// the jobs that run are the domains and race parts changes.sh found in the change
	for job, want := range map[string]string{"go-test": "fromJSON(needs.changes.outputs.domains)", "static-domain": "fromJSON(needs.changes.outputs.domains)", "race-part": "fromJSON(needs.changes.outputs.race_parts)"} {
		if !strings.Contains(strings.Join(jobs[job], "\n"), want) {
			t.Errorf("test.yml's job %s does not take its matrix from %s", job, want)
		}
	}
	// test stands for the shards, the race run and the hook gate: it runs when they fail, which a skipped check
	// would pass, and it fails then.
	if ciKey(jobs["test"], "needs") != "[changes, go-test, race, hook-gate]" || !strings.Contains(ciKey(jobs["test"], "if"), "always()") {
		t.Error("test.yml's test job does not stand for the domain jobs and the race run, whatever they end in")
	}
	if race := strings.Join(jobs["race-part"], "\n"); !strings.Contains(race, "done < gate/race.txt") || strings.Contains(race, "-race -count=1 -timeout 20m ./...") {
		t.Error("test.yml's race job does not run the race list alone under the race detector")
	}
	// race and proof stand for their parts as test does: they run when one fails or is cancelled,
	// and pass on success alone.
	for job, needs := range map[string]string{"race": "[changes, race-part]", "static": "[changes, static-domain, static-modules]", "proof": "[changes, proof-build, proof-page, proof-linked]"} {
		if ciKey(jobs[job], "needs") != needs || !strings.Contains(ciKey(jobs[job], "if"), "always()") {
			t.Errorf("test.yml's job %s does not stand for %s, whatever they end in", job, needs)
		}
	}
	if !strings.Contains(strings.Join(jobs["race"], "\n"), `[ "$RESULTS" = success ] || exit 1`) {
		t.Error("test.yml's race passes on something other than every part's success")
	}
	// each part of the proof runs for what reaches it
	for job, output := range map[string]string{"proof-build": "systems", "proof-page": "page", "proof-linked": "linked"} {
		if !strings.Contains(ciKey(jobs[job], "if"), "needs.changes.outputs."+output+" == 'true'") {
			t.Errorf("test.yml's job %s does not run for changes' %s: %s", job, output, ciKey(jobs[job], "if"))
		}
	}
	// every check the proof ran as one job runs in a part of it
	for job, want := range map[string]string{
		"proof-build":  "target: [darwin/amd64, darwin/arm64, linux/amd64, linux/arm64, freebsd/amd64, freebsd/arm64, windows/amd64, windows/arm64]",
		"proof-page":   `task run IDS="page-unit layers format-web page-tests" TESTALL=1 FULL=1 SKEIN_VERIFY=all`,
		"proof-linked": "task run IDS=linked-tmp TESTALL=1 FULL=1 SKEIN_VERIFY=all",
	} {
		if !strings.Contains(strings.Join(jobs[job], "\n"), want) {
			t.Errorf("test.yml's job %s lacks %q", job, want)
		}
	}
	if ciKey(jobs["proved"], "needs") != "[changes, test, static, proof]" {
		t.Error("test.yml's proved does not wait on test, static and proof")
	}
	// a job skipped above them must not skip proved, so it reads each result itself
	for _, want := range []string{"always()", "needs.test.result == 'success'", "needs.static.result == 'success'", "needs.proof.result == 'success'"} {
		if !strings.Contains(ciKey(jobs["proved"], "if"), want) {
			t.Errorf("test.yml's proved lacks %q: %s", want, ciKey(jobs["proved"], "if"))
		}
	}
	// proved hands its needs to birdtable/ci's verdict, which uploads proved-tree-<tree> when
	// changes names the whole tree it proved (proof-tree), every need passed and the verdict is green
	proved := strings.Join(jobs["proved"], "\n")
	for _, want := range []string{"uses: birdtable/ci/actions/verdict@", "needs: ${{ toJSON(needs) }}", "proof: true"} {
		if !strings.Contains(proved, want) {
			t.Errorf("test.yml's proved lacks %q", want)
		}
	}
	if !strings.Contains(strings.Join(jobs["changes"], "\n"), "proof-tree: ${{ steps.tree.outputs.proof-tree }}") {
		t.Error("test.yml's changes does not name the tree a whole-tree run proves (proof-tree)")
	}
	// the shared changes job (scope) runs first, and changes runs whatever it did, honouring its full
	// and running everything when it did not succeed, so a broken scope never skips a required check
	scope := strings.Join(jobs["scope"], "\n")
	for _, want := range []string{"uses: birdtable/ci/actions/changes@", "domains-file: gate/domains.txt", "batch-branch: drain-*"} {
		if !strings.Contains(scope, want) {
			t.Errorf("test.yml's scope lacks %q", want)
		}
	}
	changes := strings.Join(jobs["changes"], "\n")
	if ciKey(jobs["changes"], "needs") != "[scope]" || !strings.Contains(ciKey(jobs["changes"], "if"), "!cancelled()") {
		t.Errorf("test.yml's changes does not run after scope whatever it did: needs %q, if %s", ciKey(jobs["changes"], "needs"), ciKey(jobs["changes"], "if"))
	}
	for _, want := range []string{"SCOPE: ${{ needs.scope.result }}", "SCOPE_FULL: ${{ needs.scope.outputs.full }}"} {
		if !strings.Contains(changes, want) {
			t.Errorf("test.yml's changes lacks %q", want)
		}
	}
	// a tag's verdict asks birdtable/ci's tree-proof for a drain's or the merge queue's proof of
	// this repo's test.yml, at a commit validate-sha holds to main
	verdict := strings.Join(jobs["verdict"], "\n")
	for _, want := range []string{"actions: read", "uses: birdtable/ci/actions/validate-sha@", "uses: birdtable/ci/actions/tree-proof@", `workflow-paths: '[".github/workflows/test.yml"]'`, "proof-sources: batch,merge_group", "batch-branch: drain-*"} {
		if !strings.Contains(verdict, want) {
			t.Errorf("test.yml's verdict lacks %q", want)
		}
	}
	if !strings.Contains(wf, "GOPROXY: https://proxy.golang.org") {
		t.Error("test.yml does not fetch through the public proxy")
	}
	if strings.Contains(wf, "GOPRIVATE") {
		t.Error("test.yml fetches a module privately: every module skein needs is public")
	}
}

// test.yml runs nothing for a builder's pull request, a draft or not, unless it is labelled ci:full:
// every job either waits on changes, which runs only for a drain, the merge queue and ci:full, or
// holds that itself in its own if; main's push runs the cache job alone. A push runs a drain again
// only when it carries ci:full: every job that names the drain in that gate also asks that the
// run is not a push's.
//
// What it costs when this fails: every push to a builder's pull request takes the org's runners
// for a run the drain repeats on the same code, and the drains wait behind them; a push to a ready
// drain runs a job of its proof, or its skipped run takes the drain's group and cancels the proof.
func TestTheTestWorkflowRunsForADrainNotABuildersPullRequest(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/test.yml")
	jobs := ciJobs(wf)
	const gate = "(github.event_name == 'merge_group' || (github.event_name == 'pull_request' && (contains(github.event.pull_request.labels.*.name, 'ci:full') || (startsWith(github.head_ref, 'drain-') && github.event.pull_request.draft != true && github.event.action != 'synchronize'))))"
	if !strings.Contains(ciKey(jobs["changes"], "if"), gate) {
		t.Errorf("test.yml's changes job runs beyond a drain, the merge queue and ci:full: %s", ciKey(jobs["changes"], "if"))
	}
	for job, lines := range jobs {
		// the gate without its last parenthesis: proof adds a way to run, unproved, inside it
		if cond := ciKey(lines, "if"); strings.Contains(cond, "'ci:full') || (startsWith(github.head_ref, 'drain-')") && !strings.Contains(cond, strings.TrimSuffix(gate, ")")) {
			t.Errorf("test.yml's job %s runs on a push to a drain without ci:full: %s", job, cond)
		}
	}
	// A push to a ready drain without ci:full skips changes and proves nothing, and the ruleset
	// takes a skipped required check as passed: each of the three runs there and is red.
	for _, job := range []string{"test", "static", "proof"} {
		if !strings.Contains(ciKey(jobs[job], "if"), "|| "+ciUnproved+")") || !strings.Contains(strings.Join(jobs[job], "\n"), ciUnprovedStep) {
			t.Errorf("test.yml's required job %s is skipped, so passes, on a push to a ready drain without ci:full", job)
		}
	}
	const group = "\n    || startsWith(github.head_ref, 'drain-') && (github.event.pull_request.draft != true && github.event.action != 'synchronize' || contains(github.event.pull_request.labels.*.name, 'ci:full')) && format('test-{0}', github.ref)\n"
	if !strings.Contains(wf, group) {
		t.Error("test.yml gives a push to a drain without ci:full the drain's group, where its skipped run cancels the proof")
	}
}

// Every job of test.yml but cache waits on changes, itself or through a job it needs, or holds the
// drain, ci:full or the merge queue in its own if; one that runs past a skipped changes by a status
// function also asks that changes ran, or runs past it only on a push to a ready drain, to fail in
// its first step.
//
// What it costs when this fails: a job runs for a builder's pull request without ci:full, on the
// org's runners, or a required job runs over a changes that never ran and passes with nothing proved.
func TestEveryTestJobWaitsOnChangesOrHoldsTheGate(t *testing.T) {
	t.Parallel()
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	// waits reports whether job waits on changes, itself or through a job it needs
	var waits func(job string, seen map[string]bool) bool
	waits = func(job string, seen map[string]bool) bool {
		if seen[job] {
			return false
		}
		seen[job] = true
		for need := range strings.SplitSeq(strings.Trim(ciKey(jobs[job], "needs"), "[]"), ",") {
			if need = strings.TrimSpace(need); need == "changes" || need != "" && waits(need, seen) {
				return true
			}
		}
		return false
	}
	for job, lines := range jobs {
		cond := ciKey(lines, "if")
		switch {
		case job != "changes" && waits(job, map[string]bool{}) && (strings.Contains(cond, "!cancelled()") || strings.Contains(cond, "always()")):
			// a status function runs a job past a skipped changes, unless its if also asks, as one of
			// its terms and not as one way among others, that changes ran
			// or that runs past it only on a push to a ready drain, to fail in its first step
			if !slices.ContainsFunc(ciTerms(cond), func(term string) bool {
				return term == "needs.changes.result == 'success'" || term == "needs.changes.result != 'skipped'" || strings.HasPrefix(term, "needs.changes.outputs.") ||
					strings.HasPrefix(term, "(needs.changes.result != 'skipped' && ") && strings.HasSuffix(term, " || "+ciUnproved+")") && strings.Contains(strings.Join(jobs[job], "\n"), ciUnprovedStep)
			}) {
				t.Errorf("test.yml's job %s runs when changes is skipped: %s", job, cond)
			}
		case job == "changes" || waits(job, map[string]bool{}):
		case job == "cache":
			if !strings.Contains(cond, "github.event_name == 'push' && github.ref == 'refs/heads/main'") {
				t.Errorf("test.yml's cache job runs beyond main's push: %s", cond)
			}
		case strings.Contains(cond, "github.event_name == 'push'"):
			if !strings.Contains(cond, "startsWith(github.ref, 'refs/tags/')") {
				t.Errorf("test.yml's job %s runs on main's push, where only cache runs: %s", job, cond)
			}
		default:
			for clause := range strings.SplitSeq(cond, "||") {
				if !strings.Contains(clause, "'drain-'") && !strings.Contains(clause, "'ci:full'") && !strings.Contains(clause, "merge_group") {
					t.Errorf("test.yml's job %s can run for a builder's pull request without ci:full: %s", job, cond)
					break
				}
			}
		}
	}
}

// .golangci.yml holds the findings already in the tree by new-from-rev, which golangci-lint can
// apply only where that commit was fetched.
//
// What it costs when this fails: every old finding fails the job, on a tree that changed none.
func TestEveryJobThatLintsFetchesTheHistory(t *testing.T) {
	t.Parallel()
	if !strings.Contains(readRepoFile(t, ".golangci.yml"), "\n  new-from-rev: ") {
		t.Fatal(".golangci.yml has no new-from-rev: this test reads for one")
	}
	linting := 0
	for job, lines := range ciJobs(readRepoFile(t, ".github/workflows/test.yml")) {
		body := strings.Join(lines, "\n")
		if !strings.Contains(body, `"$lint" run`) {
			continue
		}
		linting++
		if !strings.Contains(body, "fetch-depth: 0") {
			t.Errorf("test.yml's job %s runs golangci-lint on a shallow checkout", job)
		}
	}
	if linting == 0 {
		t.Error("test.yml has no job that runs golangci-lint")
	}
}

// test.yml's static jobs vet and lint the selection through gate lintdirs, for each system it
// builds for. A scoped selection names a folder whose every file is //go:build cgo, and vet and
// golangci-lint stop on it ("build constraints exclude all Go files") where cgo is off.
//
// What it costs when this fails: a pull request that touches an engine package goes red on the
// hosted static job though nothing in it is wrong.
func TestTheStaticJobDropsFoldersThatHoldNoFileForTheBuild(t *testing.T) {
	t.Parallel()
	static := strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["static-domain"], "\n")
	for _, want := range []string{
		`"$RUNNER_TEMP/gate" lintdirs "${pkgs[@]}"`,
		`GOOS=$goos "$RUNNER_TEMP/gate" lintdirs "${pkgs[@]}"`,
		`go vet "${keep[@]}"`,
		`GOOS=$goos "$lint" run "${keep[@]}"`,
	} {
		if !strings.Contains(static, want) {
			t.Errorf("test.yml's static job lacks %q", want)
		}
	}
	if strings.Contains(static, `go vet "${pkgs[@]}"`) || strings.Contains(static, `run "${pkgs[@]}"`) {
		t.Error("test.yml's static job vets or lints the selection as named, not through gate lintdirs")
	}
}

// test.yml's hook-gate job builds the hook binary with the release's page and runs the
// Taskfile's member, and `test`, the one required check, waits on it: no second check name, and
// a skipped gate (a change that cannot move the binary) does not fail `test`.
//
// What it costs when this fails: a C package, a size or a start time the hook gate would catch
// reaches main because the hosted proof never ran it, or the branch rules need a new check.
func TestTheHookGateIsPartOfTheTestCheck(t *testing.T) {
	t.Parallel()
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	gate := strings.Join(jobs["hook-gate"], "\n")
	for _, want := range []string{"needs.changes.outputs.hookgate == 'true'", "task release-page", "task run IDS=hook-gate", "ubuntu-latest"} {
		if !strings.Contains(gate, want) {
			t.Errorf("test.yml's hook-gate job lacks %q", want)
		}
	}
	if !strings.Contains(ciKey(jobs["test"], "needs"), "hook-gate") {
		t.Error("test.yml's test job does not wait on hook-gate")
	}
	if !strings.Contains(strings.Join(jobs["test"], "\n"), `[ "$CHANGES" = success ] ||`) || !strings.Contains(ciKey(jobs["test"], "if"), "always()") {
		t.Error("test.yml's test job is skipped, which a required check takes as passed, when changes failed or the run was cancelled")
	}
	if !strings.Contains(strings.Join(jobs["test"], "\n"), "failure|cancelled) exit 1") {
		t.Error("test.yml's test job does not fail on a red hook gate, or fails on a skipped one")
	}
}

// long-runs.yml is the stage plan's night (#3574): every night on main and by hand at any sha,
// macOS, arm and Intel, race on every package, the store's writer for five minutes,
// the suite three times shuffled, fuzz, the journeys in WebKit and Chromium, the vulnerabilities,
// the licences, every commit's secrets and the release dry run, skein-engine built on each
// system's runner and joined, twice, and the two passes compared, reported on the standing issue.
//
// What it costs when this fails: what a pull request and a drain leave out is left out
// everywhere, and a macOS break waits for a user to find it.
func TestTheLongRunsRunWhatThePullRequestsLeaveOut(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/long-runs.yml")
	for _, want := range []string{
		"schedule:", "workflow_dispatch:",
		"os: [macos-latest, macos-26-intel]",
		"go test -race -count=", "go test -shuffle=on -count=3", "IDS=fuzz-long",
		"-run '^TestTheWriterHoldsOverALongRun$' -v -longrun 5m", "grep -q -e '^--- PASS: TestTheWriterHoldsOverALongRun '",
		// the whole set at any branch: no base to fetch, the page built, both browsers on the runner
		"task e2e BASE=HEAD FULL=1", "install --with-deps --only-shell chromium webkit",
		// a red journey leaves its trace behind
		"path: e2e/test-results",
		"govulncheck", "IDS=licences", "IDS=secrets-history",
		"task release-engine", "goreleaser release --snapshot --clean", "task release-carries",
		"cmp sums/dry-checksums-build/checksums.txt sums/dry-checksums-rebuild/checksums.txt",
		"needs: [os, race, store-long-run, shuffle, fuzz, journeys, vuln, licences, secrets, engine-dry-run, release-dry-run, release-dry-run-compare]",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("long-runs.yml lacks %q", want)
		}
	}
}

// Every job of long-runs.yml and test.yml that runs every package's tests fills the
// module cache first: TestRootModuleIsTidy runs go mod tidy offline, and a
// runner's cache holds only what a build asked for. A -run '^$' only compiles.
//
// What it costs when this fails: that test is red every night, or on every labelled
// race run, and a real failure beside it is read as the same red.
func TestTheLongRunsFillTheModuleCacheBeforeEveryPackage(t *testing.T) {
	t.Parallel()
	for _, wf := range []string{"long-runs.yml", "test.yml"} {
		all := 0
		for name, lines := range ciJobs(readRepoFile(t, ".github/workflows/"+wf)) {
			job := strings.Join(lines, "\n")
			run := regexp.MustCompile(`go test [^\n]*\./\.\.\.`).FindStringIndex(job)
			if run == nil || strings.Contains(job[run[0]:run[1]], "-run '^$'") {
				continue
			}
			all++
			if !strings.Contains(job[:run[0]], "run: go mod tidy -diff\n") {
				t.Errorf("%s's %s runs every package without filling the module cache first", wf, name)
			}
		}
		if all == 0 {
			t.Errorf("%s has no job that runs every package", wf)
		}
	}
}

// module.yml runs only when a person starts it, fetches the named tag through the public proxy
// alone and then requests its pkg.go.dev page (#3575).
//
// What it costs when this fails: a push publishes a version the proxy then keeps for good, the
// fetch falls back to the repository itself and proves nothing of the proxy.
func TestTheModuleWorkflowFetchesThroughTheProxyByHand(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/module.yml")
	on := wf[strings.Index(wf, "\non:\n"):strings.Index(wf, "\npermissions:")]
	for _, bad := range []string{"push:", "pull_request", "schedule:"} {
		if strings.Contains(on, bad) {
			t.Errorf("module.yml starts on %q, not by hand alone", bad)
		}
	}
	at := -1
	for _, want := range []string{
		"workflow_dispatch:", "GOPROXY: https://proxy.golang.org\n", `go mod download -json "$module@$TAG"`,
		`"https://pkg.go.dev/$module@$TAG"`,
	} {
		i := strings.Index(wf, want)
		if i <= at {
			t.Errorf("module.yml lacks %q, or has it out of order", want)
		}
		at = i
	}
	if strings.Count(wf, "${{ inputs.tag }}") != 1 || !strings.Contains(wf, "TAG: ${{ inputs.tag }}") {
		t.Error("module.yml splices the tag into a script: it reaches one as an environment variable alone")
	}
}

// go-live.yml is the canary's install (#3576, #3567): a person starts it with a tag,
// and go install fetches that tag with an emptied environment, through the public proxy, and the
// binary reports it.
//
// What it costs when this fails: the canary passes on a runner's token or a private module path,
// or on a binary that is not the tag, and the first stranger's go install is the real test.
func TestTheGoLiveInstallUsesNoCredential(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/go-live.yml")
	for _, want := range []string{
		"workflow_dispatch:", "env -i PATH=", `HOME="$home"`, "GOPROXY=https://proxy.golang.org",
		`go install "github.com/birdtable/skein/cmd/skein@$TAG"`, "version --json", `[ "$got" = "$TAG" ]`,
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("go-live.yml lacks %q", want)
		}
	}
	for _, bad := range []string{"GOPRIVATE=", "GH_TOKEN", "GITHUB_TOKEN", "github.token", "actions/checkout@", "schedule:"} {
		if strings.Contains(wf, bad) {
			t.Errorf("go-live.yml holds %q", bad)
		}
	}
}

// module.yml and go-live.yml take the tags the release publishes, vX.Y.Z and a release
// candidate of one, vX.Y.Z-rc.N, and refuse any other: each workflow's own check of its tag is
// run in bash, as its step runs it.
//
// What it costs when this fails: release.yml publishes a release candidate, and the proxy's
// fetch and the canary's install refuse its tag, so the candidate is never shown to install.
func TestTheModuleAndGoLiveWorkflowsTakeAReleaseCandidate(t *testing.T) {
	t.Parallel()
	for _, wf := range []string{"module.yml", "go-live.yml"} {
		var check string
		for l := range strings.SplitSeq(readRepoFile(t, ".github/workflows/"+wf), "\n") {
			if strings.Contains(l, `[[ "$TAG" =~ `) {
				check = strings.TrimSpace(l)
			}
		}
		if check == "" {
			t.Errorf("%s checks no tag", wf)
			continue
		}
		for tag, ok := range map[string]bool{"v0.4.0": true, "v0.4.0-rc.1": true, "v0.4.0-beta.1": false, "v0.4": false, "v0.4.0-rc.1-ci-test": false} {
			_, code := isolate.Exec(t, isolate.TempDir(t), []string{"PATH=" + os.Getenv("PATH"), "TAG=" + tag}, "", "bash", "-c", "set -euo pipefail; "+check)
			if (code == 0) != ok {
				t.Errorf("%s: the tag %s: exit %d, want taken %v", wf, tag, code, ok)
			}
		}
	}
}

// docs/repo-settings.md names as required checks the pull request's ubuntu jobs, the drain's proof
// and public-text, and the Windows and macOS legs as not required (#3574).
//
// What it costs when this fails: the required checks name a job that does not exist, so no pull
// request can merge, or a Windows or macOS runner holds every merge.
func TestTheRequiredChecksAreTheUbuntuJobsAndTheProof(t *testing.T) {
	t.Parallel()
	settings := readRepoFile(t, "docs/repo-settings.md")
	start := strings.Index(settings, "- **Required checks**")
	end := strings.Index(settings, "- **Not required:**")
	if start < 0 || end < start {
		t.Fatal("docs/repo-settings.md has no required checks, then the ones not required")
	}
	required, rest := settings[start:end], settings[end:]
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	for _, c := range []string{"test", "static", "proof"} {
		if _, ok := jobs[c]; !ok {
			t.Errorf("a required check names no job of test.yml: %s", c)
		}
		if !strings.Contains(required, "`"+c+"`") {
			t.Errorf("docs/repo-settings.md does not require %q", c)
		}
	}
	if !strings.Contains(required, "`public-text / public-text`") {
		t.Error("docs/repo-settings.md does not require public-text")
	}
	for _, c := range []string{"os", "race-all"} {
		if strings.Contains(required, "`"+c+"`") || !strings.Contains(rest, "`"+c+"`") {
			t.Errorf("docs/repo-settings.md does not name %q as not required", c)
		}
	}
	for _, want := range []string{"`NIGHTLY`", "`ci:os`", "`ci:race-all`", "`ci:full`"} {
		if !strings.Contains(settings, want) {
			t.Errorf("docs/repo-settings.md does not set %s", want)
		}
	}
}

// A drain still a draft takes no runner from test.yml, and marking it ready starts its run; a
// pull request labelled ci:full runs, a draft or not: in each job's if, every clause that names a
// drain also asks that it is not a draft, and no clause that names ci:full does. public-text runs
// on a draft all the same, reads an edit of the title or body, reads a push only where test.yml
// runs on one, starts on a label and on ready as test.yml does, and a newer run cancels the one it
// supersedes; the long runs never cancel a drain's. A pull request labelled ci:full has a group of
// its own, so a push cancels its older run and two such pull requests run side by side.
//
// What it costs when this fails: a drain being put together holds the organisation's runners
// while the heads to be proved wait, a ready drain is never tested, a ci:full head is never tested
// while it is a draft, a draft publishes text nothing read, an edit or a push that checks nothing
// cancels the run that was checking, every push to a draft takes a runner for public-text, a drain
// marked ready after a push has no public-text at its head and cannot merge, a pushed ci:full head
// waits behind a proof of the head it replaced, or one pull request's proof cancels another's.
func TestADraftRunsAsItsLabelsSayAndASupersededRunIsCancelled(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/test.yml")
	if !regexp.MustCompile(`(?m)^    types: \[.*\bready_for_review\b.*\]$`).MatchString(wf) {
		t.Error("test.yml does not start when a draft is marked ready")
	}
	drains := 0
	for job, lines := range ciJobs(wf) {
		cond := ciKey(lines, "if")
		for clause := range strings.SplitSeq(cond, "||") {
			if strings.Contains(clause, "'drain-'") {
				drains++
				if !strings.Contains(clause, "github.event.pull_request.draft != true") {
					t.Errorf("test.yml: job %s runs on a drain still a draft: %s", job, cond)
				}
			}
			if strings.Contains(clause, "'ci:full'") && strings.Contains(clause, "draft") {
				t.Errorf("test.yml: job %s skips a draft labelled ci:full: %s", job, cond)
			}
		}
	}
	if drains < 4 {
		t.Errorf("test.yml names a drain in %d clauses, want changes, proof, proved and race-all", drains)
	}
	text := readRepoFile(t, ".github/workflows/public-text.yml")
	if ciSkipsADraft(ciJobs(text), "public-text") || strings.Contains(text, "pull_request.draft") {
		t.Error("public-text.yml skips a draft, whose text is public once pushed")
	}
	// A skipped call of a reusable workflow reports a check named public-text, not the required
	// public-text / public-text, so a push it skips leaves the required check missing and holds the
	// merge. An inlined job would report the required name, skipped, which passes.
	if !strings.HasPrefix(ciKey(ciJobs(text)["public-text"], "uses"), "birdtable/ci/.github/workflows/public-text.yml@") {
		t.Error("public-text.yml's job is not a call of birdtable/ci's workflow, so a push it skips passes the required check")
	}
	for file, wants := range map[string][]string{
		"long-runs.yml": {"\n  group: long-runs-${{ github.ref }}\n  cancel-in-progress: ${{ github.ref != 'refs/heads/main' && !startsWith(github.ref, 'refs/tags/') && !startsWith(github.head_ref, 'drain-') }}\n"},
		"public-text.yml": {
			"\n    types: [opened, edited, synchronize, reopened, labeled, ready_for_review]\n",
			"github.event.action == 'edited' && !github.event.changes.title && !github.event.changes.body && format('-unread-{0}', github.run_id)",
			"github.event.action == 'labeled' && github.event.label.name != 'ci:full' && format('-unread-{0}', github.run_id)",
			"|| github.event.action == 'synchronize' && !contains(github.event.pull_request.labels.*.name, 'ci:full') && format('-unread-{0}', github.run_id) || '' }}\n",
			"\n  cancel-in-progress: true\n",
			"&& (github.event.action != 'synchronize' || contains(github.event.pull_request.labels.*.name, 'ci:full')) && (github.event.action != 'edited' || github.event.changes.title || github.event.changes.body) && (github.event.action != 'labeled' || github.event.label.name == 'ci:full') }}\n",
		},
		"test.yml": {
			"&& format('test-{0}', github.ref)\n",
			"contains(github.event.pull_request.labels.*.name, 'ci:full') && format('ci-full-{0}', github.head_ref)\n",
			"\n  cancel-in-progress: ${{ github.event_name == 'pull_request' && (startsWith(github.head_ref, 'drain-') || contains(github.event.pull_request.labels.*.name, 'ci:full')) }}\n",
		},
	} {
		text := readRepoFile(t, ".github/workflows/"+file)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
	}
	// GitHub refuses a queue beside cancel-in-progress
	if slices.ContainsFunc(ciTopBlock(wf, "concurrency"), func(l string) bool { return strings.HasPrefix(l, "queue:") }) {
		t.Error("test.yml's concurrency queues a run, which GitHub refuses beside cancel-in-progress")
	}
}

// ciUnproved is test.yml's push to a ready drain without ci:full: changes is skipped, as ci:full
// would have run it. ciUnprovedStep is the first step a required job runs there, which is red.
const (
	ciUnproved     = "github.event.action == 'synchronize' && startsWith(github.head_ref, 'drain-') && github.event.pull_request.draft != true && needs.changes.result == 'skipped'"
	ciUnprovedStep = "      - name: a push to a ready drain without ci:full proves nothing\n        if: ${{ needs.changes.result == 'skipped' }}\n        run: |\n          echo \"a push to a ready drain without ci:full runs no proof of its head: set it to draft and ready again, or give it a label\" >&2\n          exit 1\n"
)

// ciTerms is an if's terms joined by && outside any parentheses, each trimmed: every one must
// hold for the job to run.
func ciTerms(cond string) []string {
	cond = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(cond), "${{"), "}}")
	var terms []string
	depth, start := 0, 0
	for i := 0; i < len(cond); i++ {
		switch {
		case cond[i] == '(':
			depth++
		case cond[i] == ')':
			depth--
		case depth == 0 && strings.HasPrefix(cond[i:], "&&"):
			terms = append(terms, strings.TrimSpace(cond[start:i]))
			start = i + 2
		}
	}
	return append(terms, strings.TrimSpace(cond[start:]))
}

// ciSkipsADraft is whether job cannot run on a draft pull request: its if ends by saying so, or it
// waits on a job that does.
func ciSkipsADraft(jobs map[string][]string, job string) bool {
	if strings.HasSuffix(ciKey(jobs[job], "if"), "&& github.event.pull_request.draft != true }}") {
		return true
	}
	needs := strings.Trim(ciKey(jobs[job], "needs"), "[]")
	return needs != "" && slices.ContainsFunc(strings.Split(needs, ", "), func(n string) bool { return ciSkipsADraft(jobs, n) })
}

// concurrentCode is what marks a package's own code as concurrent for the race list.
func concurrentCode() *regexp.Regexp {
	return regexp.MustCompile(`go func|errgroup|sync\.(Mutex|RWMutex|WaitGroup)|<-.*chan|make\(chan`)
}

// gate/race.txt, the packages a pull request runs under the race detector, is every package whose
// own code (not its tests, nor the tooling's) runs goroutines, holds a lock or makes a channel,
// and nothing else.
//
// What it costs when this fails: a package that starts goroutines is never raced on a pull
// request, or the list names a package that is gone and go test fails on it.
func TestTheRaceListHoldsEveryConcurrentPackage(t *testing.T) {
	t.Parallel()
	var listed []string
	for l := range strings.SplitSeq(readRepoFile(t, "gate/race.txt"), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			listed = append(listed, l)
		}
	}
	found := concurrentPackages(t)
	for _, p := range found {
		if !slices.Contains(listed, p) {
			t.Errorf("gate/race.txt leaves out %s, whose own code is concurrent", p)
		}
	}
	for _, p := range listed {
		if !slices.Contains(found, p) {
			t.Errorf("gate/race.txt names %s, which holds no concurrent code or is gone", p)
		}
	}
}

// concurrentPackages are the folders under internal and cmd, slash paths from the root, whose
// non-test Go files outside the tooling, testdata and node_modules hold concurrent code. It reads
// the tree the package reads once (repoTree, G-635).
func concurrentPackages(t *testing.T) []string {
	t.Helper()
	re := concurrentCode()
	files := repoTree(t)
	var found []string
	for _, rel := range filesIn(t, func(rel string) bool { return goSource(rel) && !strings.HasPrefix(rel, "internal/tooling/") }) {
		if dir := path.Dir(rel); re.Match(files[rel].Data) && !slices.Contains(found, dir) {
			found = append(found, dir)
		}
	}
	slices.Sort(found)
	return found
}

// TestEveryPackageIsInOneDomain holds gate/domains.txt to the tree: every folder with Go files is
// placed by exactly one row, and every row places one.
//
// What it costs when this fails: a package no domain holds is tested by no job, and a drain proves
// a tree it never ran.
func TestEveryPackageIsInOneDomain(t *testing.T) {
	t.Parallel()
	// a folder go.mod ignores is in no package pattern, so no job could run it
	var ignored []string
	_, block, _ := strings.Cut(readRepoFile(t, "go.mod"), "\nignore (\n")
	block, _, _ = strings.Cut(block, "\n)")
	for l := range strings.FieldsSeq(block) {
		ignored = append(ignored, strings.TrimPrefix(l, "./")+"/")
	}
	var dirs []string
	for _, rel := range filesIn(t, func(rel string) bool { return strings.HasSuffix(rel, ".go") }) {
		d := path.Dir(rel)
		if strings.Contains("/"+d+"/", "/testdata/") || strings.Contains("/"+d, "/_") || strings.HasPrefix(d+"/", "tools/") || slices.ContainsFunc(ignored, func(i string) bool { return strings.HasPrefix(d+"/", i) }) {
			continue
		}
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	used := map[string]bool{}
	held := map[string][]string{}
	for line := range strings.SplitSeq(readRepoFile(t, "gate/domains.txt"), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 || !regexp.MustCompile(`^[a-z]+$`).MatchString(f[0]) {
			t.Errorf("gate/domains.txt: %q is not \"<domain> <path>\"", line)
			continue
		}
		row, under := strings.CutSuffix(f[1], "/...")
		for _, d := range dirs {
			if d == row || under && strings.HasPrefix(d, row+"/") {
				held[d] = append(held[d], f[0])
				used[line] = true
			}
		}
		if !used[line] {
			t.Errorf("gate/domains.txt: %q places no package", line)
		}
	}
	for _, d := range dirs {
		if len(held[d]) != 1 {
			t.Errorf("%s is in %d domains of gate/domains.txt, want one: %q", d, len(held[d]), held[d])
		}
	}
}

// The hook gate lists the C files of what cmd/skein links outside the standard library, with cgo
// on whatever the host's default, builds with it off, and reads back from the binary that it was
// off. A failed step ends the command: a bare `;` would drop the C-file check's exit status. The
// list's format is templated twice, in the call to member and in member, so it is escaped twice:
// escaped once it comes out empty, and go list then names every package.
//
// What it costs when this fails: the gate passes having checked nothing, or is red on every tree.
func TestTheHookGateListsCFilesWithCgoOn(t *testing.T) {
	t.Parallel()
	tasks := readRepoFile(t, "Taskfile.yml")
	for _, want := range []string{
		"CGO_ENABLED=0 go build -trimpath $o",
		"v=$(go version -m {{.OUT}}/hook-gate{{exeExt}})",
		`case "$v" in *CGO_ENABLED=0*)`,
		"{ o=; [ ! -s {{shellQuote .PAGE}} ] || o=-overlay={{shellQuote .PAGE}}; } &&",
	} {
		if !strings.Contains(tasks, want) {
			t.Errorf("Taskfile.yml's hook-gate lacks %q", want)
		}
	}
	_, rest, found := strings.Cut(tasks, "c=$(CGO_ENABLED=1 go list -deps -f '")
	format, _, closed := strings.Cut(rest, "' ./cmd/skein ./cmd/skein-plain)")
	if !found || !closed {
		t.Fatal("Taskfile.yml's hook-gate does not list the client's dependencies, cmd/skein's and cmd/skein-plain's, with cgo on")
	}
	for pass := range 2 {
		tmpl, err := template.New("format").Parse(format)
		if err != nil {
			t.Fatalf("pass %d of %q: %v", pass+1, format, err)
		}
		var out strings.Builder
		if err := tmpl.Execute(&out, map[string]any{}); err != nil {
			t.Fatalf("pass %d of %q: %v", pass+1, format, err)
		}
		format = out.String()
	}
	if want := "{{if and .CgoFiles (not .Standard)}}{{.ImportPath}} {{end}}"; format != want {
		t.Errorf("after go-task's two passes the list's format is %q, want %q", format, want)
	}
}

// The gathering jobs' own scripts are run: a part that was to run must have succeeded, one the
// change left out may be skipped, and a failed or cancelled part, or changes not read, is red.
//
// What it costs when this fails: a drain's proof is green over a job that never ran, or red over a
// job nothing asked for.
func TestTheGatheringJobsPassOnlyWhatWasToRun(t *testing.T) {
	t.Parallel()
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	// Each step runs in turn, as GitHub runs them; the red first step only where changes was skipped.
	run := func(job string, env ...string) bool {
		changes := ""
		for _, e := range env {
			if v, ok := strings.CutPrefix(e, "CHANGES="); ok {
				changes = v
			}
		}
		steps := strings.Split(strings.Join(jobs[job], "\n"), "\n      - name: ")[1:]
		if len(steps) == 0 {
			t.Fatalf("test.yml's job %s has no step", job)
		}
		for _, step := range steps {
			_, script, found := strings.Cut(step, "        run: |\n")
			if !found {
				t.Fatalf("test.yml's job %s has a step with no script: %q", job, step)
			}
			if strings.Contains(step, "        if: ${{ needs.changes.result == 'skipped' }}\n") && changes != "skipped" {
				continue
			}
			if _, code := isolate.Exec(t, root(t), append([]string{"PATH=" + os.Getenv("PATH")}, env...), "", "bash", "-c", "set -eo pipefail\n"+script); code != 0 {
				return false
			}
		}
		return true
	}
	// the environment of a whole tree where everything passed, then each case's changes to it
	whole := map[string][]string{
		"test":   {"CHANGES=success", "FULL=true", "GOTEST=success", "RACE=success", `RACE_PARTS=["cli fleet"]`, "HOOK=success", "HOOKGATE=true"},
		"static": {"CHANGES=success", "FULL=true", `DOMAINS=["cli"]`, "DOMAIN=success", "MODULES=success"},
		"proof": {"CHANGES=success", "FULL=true", "SYSTEMS=true", "PAGE=true", "LINKED=true",
			"BUILD_RESULT=success", "PAGE_RESULT=success", "LINKED_RESULT=success"},
	}
	for _, c := range []struct {
		job  string
		env  []string
		pass bool
	}{
		{"test", nil, true},
		{"test", []string{"CHANGES=failure"}, false},
		{"test", []string{"CHANGES=skipped"}, false},
		{"test", []string{"GOTEST=skipped"}, false},
		{"test", []string{"GOTEST=cancelled"}, false},
		{"test", []string{"RACE=skipped"}, false},
		{"test", []string{"HOOK=skipped"}, false},
		{"test", []string{"FULL=false", "RACE=skipped", "RACE_PARTS=[]", "HOOK=skipped", "HOOKGATE=false"}, true},
		{"test", []string{"FULL=false", "RACE=failure", "RACE_PARTS=[]"}, false},
		{"static", nil, true},
		{"static", []string{"CHANGES=failure"}, false},
		{"static", []string{"CHANGES=skipped"}, false},
		{"static", []string{"DOMAIN=skipped"}, false},
		{"static", []string{"MODULES=skipped"}, false},
		{"static", []string{"DOMAIN=failure"}, false},
		{"static", []string{"FULL=false", "DOMAINS=[]", "DOMAIN=skipped", "MODULES=skipped"}, true},
		{"proof", nil, true},
		{"proof", []string{"CHANGES=failure"}, false},
		{"proof", []string{"CHANGES=skipped"}, false},
		{"proof", []string{"BUILD_RESULT=skipped"}, false},
		{"proof", []string{"PAGE_RESULT=failure"}, false},
		{"proof", []string{"LINKED_RESULT=cancelled"}, false},
		{"proof", []string{"FULL=false", "SYSTEMS=false", "PAGE=false", "LINKED=false", "BUILD_RESULT=skipped", "PAGE_RESULT=skipped", "LINKED_RESULT=skipped"}, true},
		{"proof", []string{"FULL=false", "SYSTEMS=false", "BUILD_RESULT=failure"}, false},
	} {
		// a later entry of an environment wins
		if got := run(c.job, append(slices.Clone(whole[c.job]), c.env...)...); got != c.pass {
			t.Errorf("%s with %q passed = %v, want %v", c.job, c.env, got, c.pass)
		}
	}
}

// test.yml's race jobs run, between them, every package of the race list, each once, and cli's two
// jobs split its tests by one pattern: the job's own script is run for each part changes.sh names
// on a whole tree, with a go that only says what it was given.
//
// What it costs when this fails: a package or a test of the race list is run by no job, and a data
// race in it reaches main under a green race check.
func TestTheRaceJobsHoldTheWholeRaceList(t *testing.T) {
	t.Parallel()
	job := strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["race-part"], "\n")
	_, script, found := strings.Cut(job, "        run: |\n          all=()")
	pattern := regexp.MustCompile(`CLI_FLEET: '([^'/]+)'`).FindStringSubmatch(job)
	if !found || pattern == nil {
		t.Fatal("test.yml's race-part has no script over its part, or no CLI_FLEET pattern")
	}
	var list []string
	for l := range strings.SplitSeq(readRepoFile(t, "gate/race.txt"), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			list = append(list, "./"+l)
		}
	}
	parts := []string{}
	for line := range strings.SplitSeq(readRepoFile(t, "gate/domains.txt"), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.HasPrefix(line, "#") || slices.Contains(parts, f[0]) {
			continue
		}
		parts = append(parts, f[0])
	}
	if i := slices.Index(parts, "cli"); i >= 0 {
		parts = append(slices.Delete(parts, i, i+1), "cli fleet", "cli other")
	}
	var got []string
	cli := map[string][]string{}
	for _, part := range parts {
		out, code := isolate.Exec(t, root(t), []string{"PATH=" + os.Getenv("PATH"), "PART=" + part, "FULL=true", "RACE=", "CLI_FLEET=" + pattern[1]}, "",
			"bash", "-c", "set -euo pipefail\ngo() { printf '%s\\n' \"$@\"; }\nall=()"+script)
		if code != 0 {
			// a domain with no package in the race list has no job
			if strings.Contains(out, "no package of the race list is in "+part) {
				continue
			}
			t.Fatalf("race %s: exit %d:\n%s", part, code, out)
		}
		words := strings.Fields(out)
		pkgs := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return !strings.HasPrefix(w, "./") })
		if strings.HasPrefix(part, "cli ") {
			cli[part] = words
			if part == "cli other" {
				continue // the same packages as cli fleet, its other tests
			}
		}
		got = append(got, pkgs...)
	}
	slices.Sort(got)
	if want := slices.Sorted(slices.Values(list)); !slices.Equal(got, want) {
		t.Errorf("the race jobs run %q, want %q", got, want)
	}
	for part, flag := range map[string]string{"cli fleet": "-run", "cli other": "-skip"} {
		if i := slices.Index(cli[part], flag); i < 0 || i+1 >= len(cli[part]) || cli[part][i+1] != pattern[1] {
			t.Errorf("race %s does not give go test %s %s: %q", part, flag, pattern[1], cli[part])
		}
	}
}

// Race over every package, in test.yml on its label and in long-runs.yml each night, is a job a
// domain, and between them the jobs run every package of the map, cli's two by test name.
//
// What it costs when this fails: a domain's packages are never raced and the night is green, or
// race over the whole tree is one job again and takes as long as all of them.
func TestRaceOverEveryPackageIsAJobADomain(t *testing.T) {
	t.Parallel()
	var parts, domains, all, under []string
	for line := range strings.SplitSeq(readRepoFile(t, "gate/domains.txt"), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.HasPrefix(line, "#") {
			continue
		}
		// one package a row stands for the row
		pkg := strings.TrimSuffix(f[1], "/...")
		under, all = append(under, pkg), append(all, "./"+pkg)
		if !slices.Contains(domains, f[0]) {
			domains = append(domains, f[0])
		}
	}
	for _, d := range domains {
		if d == "cli" {
			parts = append(parts, "cli fleet", "cli other")
			continue
		}
		parts = append(parts, d)
	}
	for file, id := range map[string]string{".github/workflows/test.yml": "race-all", ".github/workflows/long-runs.yml": "race"} {
		job := strings.Join(ciJobs(readRepoFile(t, file))[id], "\n")
		if want := "part: [" + strings.Join(parts, ", ") + "]"; !strings.Contains(job, want) {
			t.Errorf("%s: job %s does not run %q", file, id, want)
		}
		_, script, found := strings.Cut(job, "        run: |\n          list=$(DOMAIN=")
		if !found {
			_, script, found = strings.Cut(job, "        run: |\n          count=")
			script = "count=" + script
		} else {
			script = "list=$(DOMAIN=" + script
		}
		pattern := regexp.MustCompile(`CLI_FLEET: '([^'/]+)'`).FindStringSubmatch(job)
		if !found || pattern == nil {
			t.Fatalf("%s: job %s has no script over its part, or no CLI_FLEET pattern", file, id)
		}
		var got []string
		for _, part := range parts {
			out, code := isolate.Exec(t, root(t), []string{"PATH=" + os.Getenv("PATH"), "PART=" + part, "DOMAIN_ALL=" + strings.Join(under, "\n"), "CLI_FLEET=" + pattern[1]}, "",
				"bash", "-c", "set -euo pipefail\ngo() { printf '%s\\n' \"$@\"; }\n"+script)
			if code != 0 {
				t.Fatalf("%s: %s %s: exit %d:\n%s", file, id, part, code, out)
			}
			words := strings.Fields(out)
			flag := map[string]string{"cli fleet": "-run", "cli other": "-skip"}[part]
			if i := slices.Index(words, flag); flag != "" && (i < 0 || i+1 >= len(words) || words[i+1] != pattern[1]) {
				t.Errorf("%s: %s %s does not give go test %s %s: %q", file, id, part, flag, pattern[1], words)
			}
			if part != "cli other" { // the same packages as cli fleet, its other tests
				got = append(got, slices.DeleteFunc(words, func(w string) bool { return !strings.HasPrefix(w, "./") })...)
			}
		}
		slices.Sort(got)
		if want := slices.Sorted(slices.Values(all)); !slices.Equal(got, want) {
			t.Errorf("%s: job %s runs %q, want %q", file, id, got, want)
		}
	}
}
