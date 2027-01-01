package repo

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template"
)

// ciWorkflows are the public repo's workflows beside the release (#3574): the test cycle, the long
// runs, the org's public-text check, the released tag fetched and installed as a stranger meets it (#3575, #3576),
// the flake hunt, the budget run, and the tests on Windows by hand.
func ciWorkflows() []string {
	return []string{"test.yml", "long-runs.yml", "public-text.yml", "module-live.yml", "flake-hunt.yml", "budget-run.yml", "windows-tests.yml"}
}

// ciRunners are the standard runners the workflows may name, free on a public repo. skein-database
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
			// the release dry run is main's alone: go-release refuses one on another branch
			"if: ${{ ((github.event_name == 'schedule' && vars.NIGHTLY == 'on') || (github.event_name == 'workflow_dispatch' && !github.event.repository.private)) && github.ref == 'refs/heads/main' }}",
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
// the nightly reports, keeps no credential and no cache, pins every outside action to a full sha, and runs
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

// namesSecretBlock is the one secret a workflow here may pass: public-text.yml hands birdtable/ci's
// public-text the private names list, the shape own-ci.sh's names_secret accepts, and nothing else.
var namesSecretBlock = regexp.MustCompile(`(?m)^    secrets:\n      names: \$\{\{ secrets\.PUBLIC_TEXT_NAMES \}\}\n`)

// secretPassed reports whether the workflow called name, of that code, passes or reads a secret but
// the one namesSecretBlock gives public-text.yml, once: any other secret, secrets: inherit, a second
// key under secrets:, and the same secret in another file or twice are each a secret passed.
func secretPassed(name, does string) bool {
	if name == "public-text.yml" {
		if loc := namesSecretBlock.FindStringIndex(does); loc != nil {
			does = does[:loc[0]] + does[loc[1]:]
		}
	}
	return strings.Contains(does, "secrets.") || regexp.MustCompile(`(?m)^\s*secrets:`).MatchString(does)
}

// The guard above is red on every secret but public-text.yml's names, and stays green on it.
//
// What it costs when this fails: a workflow takes a secret in a public repo's CI and the guard says nothing.
func TestTheSecretGuardLetsThroughPublicTextsNamesAlone(t *testing.T) {
	t.Parallel()
	const names = "    secrets:\n      names: ${{ secrets.PUBLIC_TEXT_NAMES }}\n"
	for _, c := range []struct {
		what, file, text string
		want             bool
	}{
		{"the names secret in public-text.yml", "public-text.yml", "jobs:\n  public-text:\n" + names, false},
		{"no secret", "test.yml", "jobs:\n  ci:\n    uses: x\n", false},
		{"the names secret in another file", "test.yml", "jobs:\n  ci:\n" + names, true},
		{"another secret under names", "public-text.yml", "jobs:\n  public-text:\n    secrets:\n      names: ${{ secrets.OTHER }}\n", true},
		{"secrets: inherit", "public-text.yml", "jobs:\n  public-text:\n    secrets: inherit\n", true},
		{"a second key", "public-text.yml", "jobs:\n  public-text:\n" + names + "      token: ${{ secrets.TOKEN }}\n", true},
		{"the names secret twice", "public-text.yml", "jobs:\n  a:\n" + names + "  b:\n" + names, true},
	} {
		if got := secretPassed(c.file, c.text); got != c.want {
			t.Errorf("%s: secretPassed = %v, and wants %v", c.what, got, c.want)
		}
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
	if secretPassed(name, does) {
		t.Errorf("%s passes or reads a secret", name)
	}
	for _, bad := range []string{"pull_request_target", "cache: true"} {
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
		if why := badUses(m[1]); why != "" {
			t.Errorf("%s: %s: %s", name, why, m[1])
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
// writes anything but the nightly's issue and its schedule (report, through nightly-report's keeper).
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
		nightly := name == "long-runs.yml" && (job == "report" && (w == "issues: write" || w == "actions: write"))
		// go-release's publish asks for contents: write and its signing job for the other two, and a called workflow may not hold more than its caller
		if name == "long-runs.yml" && job == "release-dry-run" && slices.Contains([]string{"contents: write", "id-token: write", "attestations: write"}, w) && ciKey(lines, "uses") != "" && !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "steps:" }) {
			nightly = true
		}
		// the budget run's comment job writes a pull request and runs nothing of the ref it measures
		if name == "budget-run.yml" && job == "comment" && w == "pull-requests: write" && !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "actions/checkout@") }) {
			nightly = true
		}
		if !nightly {
			t.Errorf("%s: job %s holds %s", name, job, w)
		}
	}
}

// ciGate is test.yml's gate on go-lib's call: the merge queue, a pull request labelled ci:full, and
// a drain's pull request once it is not a draft and the event is not a push to it.
const ciGate = "github.event_name == 'merge_group' || github.event_name == 'pull_request' && (contains(github.event.pull_request.labels.*.name, 'ci:full') || startsWith(github.head_ref, 'drain-') && github.event.pull_request.draft != true && github.event.action != 'synchronize')"

// ciTaskBlock is the Taskfile's task name, from its header to the next task.
func ciTaskBlock(t *testing.T, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(readRepoFile(t, "Taskfile.yml"), "\n  "+name+":\n")
	if !found {
		t.Fatalf("Taskfile.yml has no task %s", name)
	}
	// a task's own lines are indented deeper: the next key two spaces in ends it
	if end := regexp.MustCompile(`\n  [^\s#]`).FindStringIndex(rest); end != nil {
		return rest[:end[0]]
	}
	return rest
}

// test.yml is the stage plan's drain, main and tag (#3574), as a call of birdtable/ci's go-lib: a
// drain's pull request, the merge queue and a pull request labelled ci:full run the ci job, which
// is go-lib's test, race (the race list alone), static, build and extra-check jobs on ubuntu, and
// verdict, the one required check, records a drain's tree; main's push runs nothing, and a tag's
// only tag, which reads the record; macOS runs only on its label, and ci:full never runs it. A pull
// request's run starts when it is labelled, marked ready or pushed to, never on an open.
//
// What it costs when this fails: a ci:full head is proved only after its label is given again,
// every opened draft fills the Actions list with a run that skips itself, every pull request waits
// on Windows and macOS runners, a push to main tests the tree its drain already proved, or main
// gets a tree nothing proved and nothing says so.
func TestTheTestWorkflowRunsEachStageWhereItFindsSomething(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/test.yml")
	on := wf[strings.Index(wf, "\non:\n"):strings.Index(wf, "\nconcurrency:")]
	for _, want := range []string{"types: [labeled, ready_for_review, synchronize]", "merge_group:", "branches: [main]"} {
		if !strings.Contains(on, want) {
			t.Errorf("test.yml's triggers lack %q:\n%s", want, on)
		}
	}
	if strings.Contains(on, "tags:") {
		t.Error("test.yml runs on a tag: the release (release.yml, go-release) reads the drain's proof")
	}
	if strings.Contains(on, "workflow_dispatch") {
		t.Error("test.yml runs by hand: the runs by hand are a pull request's labels and long-runs.yml")
	}
	jobs := ciJobs(wf)
	for _, job := range []string{"ci", "verdict"} {
		if _, ok := jobs[job]; !ok {
			t.Errorf("test.yml has no job %s", job)
		}
	}
	if _, ok := jobs["tag"]; ok {
		t.Error("test.yml has a tag job: go-release holds validate-sha and tree-proof for the release")
	}
	for _, job := range []string{"verdict"} {
		if ciKey(jobs[job], "runs-on") != "ubuntu-latest" {
			t.Errorf("test.yml's job %s is not ubuntu's alone: %s", job, ciKey(jobs[job], "runs-on"))
		}
	}
	// the call is go-lib at main, and its inputs are the repo's own settings
	if got := ciKey(jobs["ci"], "uses"); got != "birdtable/ci/.github/workflows/go-lib.yml@main" {
		t.Errorf("test.yml's ci job does not call go-lib at main: %q", got)
	}
	call := strings.Join(jobs["ci"], "\n")
	for _, want := range []string{
		"select: domain",
		`select-command: cd "$CI_HEAD_DIR" && go tool -modfile=tools/task.mod task select BASE="$CI_BASE"`,
		"domains-file: gate/domains.txt", "race-file: gate/race.txt", "batch-branch: drain-*",
		"gate/**", "hooks/**", ".golangci*", ".goreleaser*", ".gitleaks*", "internal/tooling/fixtures/**",
		"prepare: .github/ci/prepare.sh", "lint-task: ci-lint",
		`build-targets: '["darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "freebsd/amd64", "freebsd/arm64", "windows/amd64", "windows/arm64"]'`,
	} {
		if !strings.Contains(call, want) {
			t.Errorf("test.yml's ci job lacks %q", want)
		}
	}
	// A drain's go test runs on Linux, and the call says so: ci:os adds macOS by hand. Windows is WSL's, as
	// Linux (docs/wsl.md), so it is a build target. ci-update alone runs on all three.
	for _, want := range []string{`os-pr: '["ubuntu-latest"]'`, `os-label: '["macos-latest"]'`, "macos: never"} {
		if !strings.Contains(call, want) {
			t.Errorf("test.yml's ci job lacks %q: a drain runs no go test of every package on macOS, and ci:os adds it", want)
		}
	}
	// ci:full carries ci:race-all alone, and the header says so: a drain's proof is Linux, and macOS is the
	// label ci:os. The header, the call and the docs agree.
	const implies = `label-implies: '{"ci:full": ["ci:race-all"]}'`
	if !strings.Contains(call, implies) {
		t.Errorf("test.yml's ci job lacks %s: ci:full would give no race-all, or give macOS", implies)
	}
	header := wf[:strings.Index(wf, "\nname: test\n")]
	if !strings.Contains(header, "ci:full gives the whole tree with race-all") || strings.Contains(header, "includes the macOS leg") {
		t.Error("test.yml's header does not say that ci:full gives race-all alone, which its call does")
	}
	if !strings.Contains(readRepoFile(t, "docs/repo-settings.md"), "carries `ci:race-all` with it") {
		t.Error("docs/repo-settings.md does not say that ci:full carries ci:race-all")
	}
	// skein's own checks are tasks of the Taskfile, each of which exists
	tasks := readRepoFile(t, "Taskfile.yml")
	for _, task := range []string{"ci-hook-gate", "ci-linked-tmp", "ci-licences", "ci-new-tests-1", "ci-os-files", "ci-update", "ci-engine-link", "ci-lint"} {
		if !strings.Contains(call, `"task": "`+task+`"`) && !strings.Contains(call, "lint-task: "+task) {
			t.Errorf("test.yml's ci job does not name the task %s", task)
		}
		if !strings.Contains(tasks, "\n  "+task+":\n") {
			t.Errorf("Taskfile.yml has no task %s, which test.yml's ci job runs", task)
		}
	}
	// The new tests run in parts side by side: a part the call or the Taskfile lacks is tests that
	// run nowhere while the rest is green.
	parts := strings.Count(tasks, "\n  ci-new-tests-")
	if got := strings.Count(call, `"task": "ci-new-tests`); parts == 0 || got != parts {
		t.Errorf("test.yml's ci job names %d parts of the new tests, the Taskfile has %d", got, parts)
	}
	for k := 1; k <= parts; k++ {
		name := fmt.Sprintf("ci-new-tests-%d", k)
		if !strings.Contains(call, `"task": "`+name+`"`) {
			t.Errorf("test.yml's ci job does not name the task %s", name)
		}
		_, body, _ := strings.Cut(tasks, "\n  "+name+":\n")
		body, _, _ = strings.Cut(body, "judge new-tests")
		if !strings.Contains(body, fmt.Sprintf("RACE=1 PART=%d/%d'", k, parts)) {
			t.Errorf("Taskfile.yml's %s does not run part %d of %d", name, k, parts)
		}
	}
	prepare := readRepoFile(t, ".github/ci/prepare.sh")
	for _, want := range []string{"export GOPROXY=https://proxy.golang.org\n", "echo GOPROXY=https://proxy.golang.org\n", "GOFLAGS=-mod=mod", "SKEIN_TEST=all", "SKEIN_TEST_TIMEOUT=", "SKEIN_ACCEPT_TIMEOUT="} {
		if !strings.Contains(prepare, want) {
			t.Errorf(".github/ci/prepare.sh does not set %s, which a called workflow cannot read from test.yml", want)
		}
	}
	// verdict hands its needs to birdtable/ci's verdict, which uploads proved-tree-<tree> when the
	// whole tree of a drain or the merge queue is green
	verdict := strings.Join(jobs["verdict"], "\n")
	for _, want := range []string{"uses: birdtable/ci/actions/verdict@", ciVerdictNeeds, "proof: true", "drain-needs-label: ci:full", "own-ci: true"} {
		if !strings.Contains(verdict, want) {
			t.Errorf("test.yml's verdict lacks %q", want)
		}
	}
	if strings.Contains(wf, "GOPRIVATE") {
		t.Error("test.yml fetches a module privately: every module skein needs is public")
	}
}

// ciVerdictNeeds is what verdict reads: on a draft labelled ci:full, one failed need named for why
// in place of the call, whose every test job go-lib skips on a draft while it ends green.
const ciVerdictNeeds = `needs: >-
            ${{ github.event.pull_request.draft == true && contains(github.event.pull_request.labels.*.name, 'ci:full')
            && '{"draft: no test ran":{"result":"failure","outputs":{}}}' || toJSON(needs) }}`

// A draft labelled ci:full calls go-lib, which skips every test job on a draft, so its verdict is
// red and says so; the skip stays, so a parked draft takes no test runner.
//
// What it costs when this fails: a run that tested nothing reads as a proof of its head.
func TestADraftLabelledCiFullDoesNotPass(t *testing.T) {
	t.Parallel()
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	if !strings.Contains(strings.Join(jobs["verdict"], "\n"), ciVerdictNeeds) {
		t.Error("test.yml's verdict is green on a draft labelled ci:full, where no test ran")
	}
	if ciKey(jobs["ci"], "draft") != "" || strings.Contains(strings.Join(jobs["ci"], "\n"), "\n      draft:") {
		t.Error("test.yml's go-lib call sets draft:, so a parked draft takes test runners")
	}
}

// test.yml runs nothing for a builder's pull request, a draft or not, unless it is labelled ci:full:
// the ci job holds the drain, the merge queue and ci:full in its own if, and main's push runs
// nothing. A push runs a drain again only when it carries ci:full: the gate and the group both say
// so, and verdict is red on the push the gate skips.
//
// What it costs when this fails: every push to a builder's pull request takes the org's runners
// for a run the drain repeats on the same code, and the drains wait behind them; a push to a ready
// drain runs a job of its proof, or its skipped run takes the drain's group and cancels the proof.
func TestTheTestWorkflowRunsForADrainNotABuildersPullRequest(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/test.yml")
	jobs := ciJobs(wf)
	if want := "${{ !github.event.repository.private && (" + ciGate + ") }}"; ciKey(jobs["ci"], "if") != want {
		t.Errorf("test.yml's ci job runs beyond a drain, the merge queue and ci:full: %s", ciKey(jobs["ci"], "if"))
	}
	for job, lines := range jobs {
		cond := ciKey(lines, "if")
		if job != "ci" && (strings.Contains(cond, "'ci:full'") || strings.Contains(cond, "'drain-'")) {
			t.Errorf("test.yml's job %s names the drain or ci:full itself, beside the ci job's gate: %s", job, cond)
		}
		if strings.Contains(cond, "github.event_name == 'push'") {
			t.Errorf("test.yml's job %s runs on a push, where nothing runs: %s", job, cond)
		}
	}
	// A push to a ready drain without ci:full skips the call and proves nothing, and the ruleset
	// takes a skipped required check as passed: verdict runs there and is red, by birdtable/ci's
	// drain-needs-label input, with no step of its own.
	if v := strings.Join(jobs["verdict"], "\n"); !strings.Contains(v, "drain-needs-label: ci:full") || strings.Contains(v, "      - name:") {
		t.Error("test.yml's required job verdict is not red on a push to a ready drain without ci:full, where its call is skipped")
	}
	const group = "\n    || startsWith(github.head_ref, 'drain-') && (github.event.pull_request.draft != true && github.event.action != 'synchronize' || contains(github.event.pull_request.labels.*.name, 'ci:full')) && format('test-{0}', github.ref)\n"
	if !strings.Contains(wf, group) {
		t.Error("test.yml gives a push to a drain without ci:full the drain's group, where its skipped run cancels the proof")
	}
}

// Every job of test.yml holds the gate or waits on the call: ci in its own if, verdict by needing
// ci and running past it by always() on every event but a push, tag on a tag's push alone; nothing
// else, so a new job is placed here.
//
// What it costs when this fails: a job runs for a builder's pull request without ci:full, on the
// org's runners, or the required check is skipped, and a skipped one passes with nothing proved.
func TestEveryTestJobWaitsOnTheCallOrHoldsTheGate(t *testing.T) {
	t.Parallel()
	for job, lines := range ciJobs(readRepoFile(t, ".github/workflows/test.yml")) {
		cond := ciKey(lines, "if")
		switch job {
		case "ci":
			if !strings.Contains(cond, "("+ciGate+")") {
				t.Errorf("test.yml's ci job does not hold the gate: %s", cond)
			}
		case "verdict":
			if ciKey(lines, "needs") != "[ci]" || !strings.Contains(cond, "always()") || !strings.Contains(cond, "github.event_name != 'push'") {
				t.Errorf("test.yml's verdict does not stand for the call whatever it ends in, or runs on a push: needs %q, if %s", ciKey(lines, "needs"), cond)
			}
		case "tag":
			if !strings.Contains(cond, "github.event_name == 'push' && startsWith(github.ref, 'refs/tags/')") {
				t.Errorf("test.yml's tag job runs beyond a tag's push: %s", cond)
			}
		default:
			t.Errorf("test.yml's job %s is neither the call, its verdict nor the tag's proof: place it", job)
		}
	}
}

// .golangci.yml holds the findings already in the tree by new-from-rev, which golangci-lint can
// apply only where that commit was fetched; go-lib's static job fetches the history, and runs the
// Taskfile's ci-lint, which gives golangci-lint the base it is told.
//
// What it costs when this fails: every old finding fails the job, on a tree that changed none.
func TestTheLintTaskHoldsTheFindingsAlreadyInTheTree(t *testing.T) {
	t.Parallel()
	if !strings.Contains(readRepoFile(t, ".golangci.yml"), "\n  new-from-rev: ") {
		t.Fatal(".golangci.yml has no new-from-rev: this test reads for one")
	}
	if !strings.Contains(strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["ci"], "\n"), "lint-task: ci-lint") {
		t.Error("test.yml's ci job runs no golangci-lint: it names no lint-task ci-lint")
	}
	lint := ciTaskBlock(t, "ci-lint")
	for _, want := range []string{"{{.GOLANGCI}} run", "--new-from-rev={{.CI_LINT_NEW_FROM_REV}}"} {
		if !strings.Contains(lint, want) {
			t.Errorf("Taskfile.yml's ci-lint lacks %q", want)
		}
	}
}

// The Taskfile's ci-lint, the lint test.yml's static jobs run, lints the selection through gate
// lintdirs, for each system it builds for. A scoped selection names a folder whose every file is
// //go:build cgo, and golangci-lint stops on it ("build constraints exclude all Go files") where
// cgo is off.
//
// What it costs when this fails: a pull request that touches an engine package goes red on the
// hosted static job though nothing in it is wrong.
func TestTheLintTaskDropsFoldersThatHoldNoFileForTheBuild(t *testing.T) {
	t.Parallel()
	lint := ciTaskBlock(t, "ci-lint")
	for _, want := range []string{"for: [linux, darwin]", "GOOS={{.ITEM}} {{.GATE}} lintdirs {{.CI_PKGS}}", "GOOS={{.ITEM}} {{.GOLANGCI}} run", "$d"} {
		if !strings.Contains(lint, want) {
			t.Errorf("Taskfile.yml's ci-lint lacks %q", want)
		}
	}
	if strings.Contains(lint, "{{end}} {{.CI_PKGS}}") {
		t.Error("Taskfile.yml's ci-lint lints the selection as named, not through gate lintdirs")
	}
}

// test.yml's hook gate is an extra check of the ci call, the Taskfile's ci-hook-gate, which runs
// the gate's member; `verdict`, the one required check, waits
// on the call: no second check name, and a gate the change cannot move is skipped by its paths and
// does not fail `verdict`.
//
// What it costs when this fails: a C package, a size or a start time the hook gate would catch
// reaches main because the hosted proof never ran it, or the branch rules need a new check.
func TestTheHookGateIsPartOfTheVerdict(t *testing.T) {
	t.Parallel()
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	call := strings.Join(jobs["ci"], "\n")
	for _, want := range []string{`"task": "ci-hook-gate"`, `"cmd/**"`, `"internal/hook/**"`} {
		if !strings.Contains(call, want) {
			t.Errorf("test.yml's ci job lacks %q", want)
		}
	}
	gate := ciTaskBlock(t, "ci-hook-gate")
	for _, want := range []string{"hook-gate", "judge hook-gate"} {
		if !strings.Contains(gate, want) {
			t.Errorf("Taskfile.yml's ci-hook-gate lacks %q", want)
		}
	}
	if ciKey(jobs["verdict"], "needs") != "[ci]" || !strings.Contains(ciKey(jobs["verdict"], "if"), "always()") {
		t.Error("test.yml's verdict is skipped, which a required check takes as passed, when the call failed or the run was cancelled")
	}
}

// A drain links skein-database for Linux on arm64 as the release does: on that system's own runner, by
// the script go-release runs an engine-command with, in the image release.yml names, and counts what
// its table of addresses holds. It runs for a change to anything that program links, or that builds it.
//
// What it costs when this fails: a skein-database that links nowhere but on amd64 reaches the tag, and the
// release can't be published, as v0.5.1 could not.
func TestADrainLinksTheArmEngineAsTheReleaseDoes(t *testing.T) {
	t.Parallel()
	call := strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["ci"], "\n")
	_, entry, _ := strings.Cut(call, `{"task": "ci-engine-link"`)
	entry, _, _ = strings.Cut(entry, "}")
	for _, want := range []string{`"ubuntu-24.04-arm"`, `"go.mod"`, `"go.sum"`, `"Taskfile.yml"`, `"tools/**"`, `"cmd/**"`, `"internal/**"`, `".github/**"`} {
		if !strings.Contains(entry, want) {
			t.Errorf("test.yml's ci-engine-link lacks %s", want)
		}
	}
	link := ciTaskBlock(t, "ci-engine-link")
	for _, want := range []string{"engine-image .github/workflows/release.yml", "release-engine TARGET=", "engine-table TARGET=", "go-lib/engine-check.sh"} {
		if !strings.Contains(link, want) {
			t.Errorf("Taskfile.yml's ci-engine-link lacks %q", want)
		}
	}
}

// A drain updates a running fleet from the last release to its tree and back, or on an elevated
// runner, Windows', replaces the programs alone, and no other test of it runs on Windows, which is
// WSL's, as Linux. The test is behind a build tag and go test exits 0 where nothing matches, so the
// task gives the tag and reads the test's own PASS line.
//
// What it costs when this fails: an update no drain has made reaches a person's machine, and the
// first to learn that it loses an agent, or can't go back, is that person.
func TestADrainUpdatesFromTheLastReleaseOnEachSystem(t *testing.T) {
	t.Parallel()
	call := strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["ci"], "\n")
	const update = `{"task": "ci-update", "systems": ["ubuntu-latest", "macos-latest", "windows-latest"]}`
	if !strings.Contains(call, update) {
		t.Errorf("test.yml's ci job lacks %s", update)
	}
	if strings.Contains(strings.Replace(call, update, "", 1), "windows-latest") {
		t.Error("test.yml's ci job runs a test on Windows beside ci-update")
	}
	const name = "TestAnUpdateFromTheReleaseBeforeKeepsTheFleet"
	task := ciTaskBlock(t, "ci-update")
	for _, want := range []string{"-tags update", "-run '^" + name + "$'", `*"--- PASS: ` + name + ` ("*) ;;`} {
		if !strings.Contains(task, want) {
			t.Errorf("Taskfile.yml's ci-update lacks %q", want)
		}
	}
	if strings.Contains(task, "$(mktemp") {
		t.Error("Taskfile.yml's ci-update asks go-task's shell for a temp file, which it can't make on Windows: the test never starts there")
	}
	test := readRepoFile(t, "internal/tooling/acceptance/update_test.go")
	if !strings.HasPrefix(test, "//go:build cgo && update\n") || !strings.Contains(test, "\nfunc "+name+"(") {
		t.Errorf("internal/tooling/acceptance/update_test.go holds no %s behind the tag update", name)
	}
}

// long-runs.yml is the stage plan's night (#3574): every night on main and by hand at any sha.
// birdtable/ci's go-nightly runs go test on Linux and macOS (Intel report-only), race on every
// package, fuzz and the vulnerabilities for each system, every night in full, each test three times
// shuffled (count 3); skein's own checks are tasks it runs: the store's writer for five minutes, the
// licences read at HEAD (go-nightly sets no CI_BASE), every commit's secrets. Beside the call, the release dry run, birdtable/ci's go-release.yml with dry-run: skein-database built on each
// system's runner and joined, twice, and the two passes compared; all of it reported on the standing issue.
//
// What it costs when this fails: what a pull request and a drain leave out is left out
// everywhere, and a macOS break waits for a user to find it.
func TestTheLongRunsRunWhatThePullRequestsLeaveOut(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/long-runs.yml")
	for _, want := range []string{
		"schedule:", "workflow_dispatch:",
		"uses: birdtable/ci/.github/workflows/go-release.yml@", "dry-run: true",
		"task release-engine", "goreleaser release --snapshot --clean\n        go tool -modfile=tools/task.mod task release-pack\n", "task release-carries",
		"needs: [nightly, release-dry-run]",
		"vuln: ${{ needs.nightly.outputs.vuln }}",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("long-runs.yml lacks %q", want)
		}
	}
	call := strings.Join(ciJobs(wf)["nightly"], "\n")
	for _, want := range []string{
		"uses: birdtable/ci/.github/workflows/go-nightly.yml@",
		"domains-file: gate/domains.txt", "race-file: gate/race.txt",
		`os-pr: '["ubuntu-latest"]'`, `os-extra: '["macos-latest", "macos-26-intel"]'`, "intel-day: tuesday",
		"race: linux", "fuzztime: 1m", "only-if-moved: false",
		// the suite three times shuffled: go-nightly's test jobs run go test -shuffle=on -count=3
		"count: 3",
		`vuln-goos: '["linux", "darwin", "windows"]'`,
		// secrets-history reads every commit
		"fetch-depth: 0",
		"prepare: .github/ci/prepare.sh",
	} {
		if !strings.Contains(call, want) {
			t.Errorf("long-runs.yml's nightly job lacks %q", want)
		}
	}
	// go-nightly holds a package with no passing test, and a skip, red as go-lib does: the night
	// names the same packages and skips as the pull request's call.
	pr := readRepoFile(t, ".github/workflows/test.yml")
	for _, key := range []string{"no-test-packages", "allowed-skips"} {
		if got, want := ciList(wf, key), ciList(pr, key); got == "" || got != want {
			t.Errorf("long-runs.yml's %s is not test.yml's", key)
		}
	}
	tasks := readRepoFile(t, "Taskfile.yml")
	for _, task := range []string{"ci-store-long-run", "ci-licences", "ci-secrets-history"} {
		if !strings.Contains(call, `{"task": "`+task+`"`) {
			t.Errorf("long-runs.yml's nightly job does not name the task %s", task)
		}
		if !strings.Contains(tasks, "\n  "+task+":\n") {
			t.Errorf("Taskfile.yml has no task %s, which long-runs.yml's nightly job runs", task)
		}
	}
	for _, want := range []string{
		"{{.CHILD}} licences {{.PASS}} BASE={{shellQuote (default \"HEAD\" .CI_BASE)}} FULL=1",
		"-run '^TestTheWriterHoldsOverALongRun$' -v -longrun 5m", "grep -q -e '^--- PASS: TestTheWriterHoldsOverALongRun '",
		"{{.CHILD}} secrets-history {{.PASS}}",
	} {
		if !strings.Contains(tasks, want) {
			t.Errorf("Taskfile.yml's long-runs tasks lack %q", want)
		}
	}
}

// Every job that runs every package's tests fills the module cache first: TestRootModuleIsTidy runs
// go mod tidy offline, and a runner's cache holds only what a build asked for. test.yml's tests are
// go-lib's and long-runs.yml's are go-nightly's, which fetch only what a build asks for: their
// prepare, .github/ci/prepare.sh, fills the cache before every test job, and no job of long-runs.yml
// runs every package itself.
//
// What it costs when this fails: that test is red every night, or on every drain, and a real
// failure beside it is read as the same red.
func TestTheLongRunsFillTheModuleCacheBeforeEveryPackage(t *testing.T) {
	t.Parallel()
	if !strings.Contains(strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["ci"], "\n"), "prepare: .github/ci/prepare.sh") {
		t.Error("test.yml's ci job runs no prepare: nothing fills the module cache before go-lib's tests")
	}
	if prepare := readRepoFile(t, ".github/ci/prepare.sh"); !strings.Contains(prepare, "if ! go mod tidy -diff >/dev/null; then") {
		t.Error(".github/ci/prepare.sh does not fill the module cache with go mod tidy -diff")
	}
	if !strings.Contains(strings.Join(ciJobs(readRepoFile(t, ".github/workflows/long-runs.yml"))["nightly"], "\n"), "prepare: .github/ci/prepare.sh") {
		t.Error("long-runs.yml's nightly job runs no prepare: nothing fills the module cache before go-nightly's tests")
	}
	for name, lines := range ciJobs(readRepoFile(t, ".github/workflows/long-runs.yml")) {
		if job := strings.Join(lines, "\n"); regexp.MustCompile(`go test [^\n]*\./\.\.\.`).MatchString(job) {
			t.Errorf("long-runs.yml's %s runs every package itself: go-nightly runs them, after prepare", name)
		}
	}
}

// badUses is what is wrong with a uses line's target, "" for nothing: birdtable/ci's workflows and
// actions are taken at main, so a fix there reaches this repo on its next run; an action of this
// repo is a path; any other is pinned to a full commit sha, since its owner can move a tag.
func badUses(target string) string {
	path, ref, _ := strings.Cut(target, "@")
	switch {
	case strings.HasPrefix(target, "./.github/actions/"):
		return ""
	case strings.HasPrefix(strings.ToLower(path), "birdtable/ci/"):
		if !regexp.MustCompile(`^birdtable/ci/(\.github/workflows/[\w-]+\.yml|actions/[\w-]+)$`).MatchString(path) || ref != "main" {
			return "a call of birdtable/ci that is not at main"
		}
	case !regexp.MustCompile(`^[\w.-]+/[\w./-]+$`).MatchString(path) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(ref):
		return "an outside action not pinned to a full sha"
	}
	return ""
}

// The rule on a uses line lets main through for birdtable/ci alone.
//
// What it costs when this fails: an outside action runs at a branch its owner can move, under the
// release's token, or a call of birdtable/ci stays at an old commit and misses its fixes.
func TestOnlyTheSharedWorkflowsAreTakenAtMain(t *testing.T) {
	t.Parallel()
	sha := strings.Repeat("a1", 20)
	for target, ok := range map[string]bool{
		"birdtable/ci/.github/workflows/go-lib.yml@main":   true,
		"birdtable/ci/actions/verdict@main":                true,
		"actions/checkout@" + sha:                          true,
		"github/codeql-action/init@" + sha:                 true,
		"./.github/actions/setup":                          true,
		"birdtable/ci/.github/workflows/go-lib.yml@" + sha: false,
		"birdtable/ci/actions/verdict@v1":                  false,
		"birdtable/ci/actions/verdict@main/x":              false,
		"birdtable/ci/actions/verdict":                     false,
		"birdtable/ci-fork/actions/verdict@main":           false,
		"birdtable/other/actions/verdict@main":             false,
		"actions/checkout@main":                            false,
		"actions/checkout@v5":                              false,
		"actions/checkout@" + sha[:12]:                     false,
	} {
		if why := badUses(target); (why == "") != ok {
			t.Errorf("%s: %q, want allowed %v", target, why, ok)
		}
	}
}

// module-live.yml is the released tag as a stranger meets it: a caller of birdtable/ci's
// go-module-live.yml at main, started by a tag or by hand with one, that installs the
// skein program from the public proxy and fetches the module (the checks go-live.yml and module.yml
// made, #3575, #3576, #3567). It has no step of its own.
//
// What it costs when this fails: the canary passes on a runner's token or a binary that is not the
// tag, a tag made by the release candidate's shape is refused, or a check the old workflows made
// is dropped and the first stranger's go install is the real test.
func TestTheModuleLiveWorkflowIsACallerOfGoModuleLive(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/module-live.yml")
	for _, want := range []string{
		"\n  push:\n    tags:\n      - 'v*'\n", "\n  workflow_dispatch:\n", "required: true",
		"/.github/workflows/go-module-live.yml@", "module: github.com/birdtable/skein\n",
		"tag: ${{ inputs.tag || github.ref_name }}\n", `packages: '["github.com/birdtable/skein/cmd/skein"]'`,
		"version-args: version --json\n",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("module-live.yml lacks %q", want)
		}
	}
	for _, bad := range []string{"\n    steps:", "secrets.", "\n  schedule:", "\n  pull_request", "GOPRIVATE", "actions/checkout"} {
		if strings.Contains(wf, bad) {
			t.Errorf("module-live.yml holds %q", bad)
		}
	}
	if !strings.Contains(wf, "uses: birdtable/ci/.github/workflows/go-module-live.yml@main\n") {
		t.Error("module-live.yml does not call go-module-live.yml at main")
	}
	for _, gone := range []string{"module.yml", "go-live.yml"} {
		if _, err := os.Stat(filepath.Join(root(t), ".github/workflows", gone)); err == nil {
			t.Errorf("%s is still here: module-live.yml replaces it", gone)
		}
	}
}

// docs/repo-settings.md names as the required checks `verdict`, test.yml's one job that reads the
// whole call, and public-text, and the macOS leg as not required (#3574).
//
// What it costs when this fails: the required checks name a job that does not exist, so no pull
// request can merge, a skipped one the ruleset takes as passed, or a macOS runner holds every merge.
func TestTheRequiredCheckIsTheVerdict(t *testing.T) {
	t.Parallel()
	settings := readRepoFile(t, "docs/repo-settings.md")
	start := strings.Index(settings, "- **Required checks**")
	end := strings.Index(settings, "- **Not required:**")
	if start < 0 || end < start {
		t.Fatal("docs/repo-settings.md has no required checks, then the ones not required")
	}
	required, rest := settings[start:end], settings[end:]
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	if _, ok := jobs["verdict"]; !ok {
		t.Error("the required check names no job of test.yml: verdict")
	}
	if !strings.Contains(required, "  - `verdict`") {
		t.Error("docs/repo-settings.md does not require `verdict`")
	}
	// the three checks the multi-job file reported are no job of test.yml, so none is required
	for _, c := range []string{"test", "static", "proof"} {
		if _, ok := jobs[c]; ok || strings.Contains(required, "  - `"+c+"`") {
			t.Errorf("%q is a job of test.yml or a required check: verdict is the one", c)
		}
	}
	if !strings.Contains(required, "`public-text / public-text`") {
		t.Error("docs/repo-settings.md does not require public-text")
	}
	if strings.Contains(required, "macOS") || !strings.Contains(rest, "macOS") {
		t.Error("docs/repo-settings.md does not name the macOS job as not required")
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
	// the gates are each job's if, and the call-skipped verdict reads beside ci's
	gates := map[string]string{}
	for job, lines := range ciJobs(wf) {
		gates[job] = ciKey(lines, "if")
	}
	gates["verdict (call-skipped)"] = regexp.MustCompile(`(?m)^\s+call-skipped: (.+)$`).FindStringSubmatch(strings.Join(ciJobs(wf)["verdict"], "\n"))[1]
	for job, cond := range gates {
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
	if drains < 2 {
		t.Errorf("test.yml names a drain in %d clauses, want ci's if and verdict's call-skipped", drains)
	}
	text := readRepoFile(t, ".github/workflows/public-text.yml")
	// the job's if names no draft; the standard concurrency block above it does, for a drain's group
	if ciSkipsADraft(ciJobs(text), "public-text") || strings.Contains(strings.Join(ciJobs(text)["public-text"], "\n"), "pull_request.draft") {
		t.Error("public-text.yml skips a draft, whose text is public once pushed")
	}
	// A skipped call of a reusable workflow reports a check named public-text, not the required
	// public-text / public-text, so a push it skips leaves the required check missing and holds the
	// merge. An inlined job would report the required name, skipped, which passes.
	if !strings.HasPrefix(ciKey(ciJobs(text)["public-text"], "uses"), "birdtable/ci/.github/workflows/public-text.yml@") {
		t.Error("public-text.yml's job is not a call of birdtable/ci's workflow, so a push it skips passes the required check")
	}
	// each file carries birdtable/ci's standard concurrency block, named for itself
	for file, wants := range map[string][]string{
		"long-runs.yml": {
			"github.ref_type == 'tag' && format('long-runs-release-{0}', github.ref_name)\n",
			"github.event.action == 'edited' && !github.event.changes.title && !github.event.changes.body && format('long-runs-unread-{0}', github.run_id)\n",
			"&& format('long-runs-{0}', github.ref)\n",
			"contains(github.event.pull_request.labels.*.name, 'ci:full') && format('long-runs-ci-full-{0}', github.ref)\n",
			"github.event.action == 'labeled' && !contains(fromJSON('[\"ci:full\",\"ci:os\",\"ci:race-all\"]'), github.event.label.name) && format('long-runs-label-{0}', github.run_id)\n",
			"\n  cancel-in-progress: ${{ github.event_name == 'pull_request' && (startsWith(github.head_ref, 'drain-') || contains(github.event.pull_request.labels.*.name, 'ci:full')) }}\n",
		},
		"public-text.yml": {
			"github.ref_type == 'tag' && format('public-text-release-{0}', github.ref_name)\n",
			"github.event.action == 'edited' && !github.event.changes.title && !github.event.changes.body && format('public-text-unread-{0}', github.run_id)\n",
			"&& format('public-text-{0}', github.ref)\n",
			"contains(github.event.pull_request.labels.*.name, 'ci:full') && format('public-text-ci-full-{0}', github.ref)\n",
			"github.event.action == 'labeled' && !contains(fromJSON('[\"ci:full\",\"ci:os\",\"ci:race-all\"]'), github.event.label.name) && format('public-text-label-{0}', github.run_id)\n",
			"\n  cancel-in-progress: ${{ github.event_name == 'pull_request' && (startsWith(github.head_ref, 'drain-') || contains(github.event.pull_request.labels.*.name, 'ci:full')) }}\n",
			"\n    types: [opened, edited, synchronize, reopened, labeled, ready_for_review]\n",
			"&& (github.event.action != 'synchronize' || contains(github.event.pull_request.labels.*.name, 'ci:full')) && (github.event.action != 'edited' || github.event.changes.title || github.event.changes.body) }}\n",
		},
		"test.yml": {
			"github.ref_type == 'tag' && format('test-release-{0}', github.ref_name)\n",
			"github.event.action == 'edited' && !github.event.changes.title && !github.event.changes.body && format('test-unread-{0}', github.run_id)\n",
			"&& format('test-{0}', github.ref)\n",
			"contains(github.event.pull_request.labels.*.name, 'ci:full') && format('test-ci-full-{0}', github.ref)\n",
			"github.event.action == 'labeled' && !contains(fromJSON('[\"ci:full\",\"ci:os\",\"ci:race-all\"]'), github.event.label.name) && format('test-label-{0}', github.run_id)\n",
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

// The hook gate lists the C files of what cmd/skein, cmd/skein-plain,
// cmd/skein-hook and cmd/skein-engine link outside the standard library, with cgo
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
		"CGO_ENABLED=0 go build -trimpath -ldflags",
		"v=$(go version -m {{.OUT}}/hook-gate{{exeExt}})",
		`case "$v" in *CGO_ENABLED=0*)`,
	} {
		if !strings.Contains(tasks, want) {
			t.Errorf("Taskfile.yml's hook-gate lacks %q", want)
		}
	}
	_, rest, found := strings.Cut(tasks, "c=$(CGO_ENABLED=1 go list -deps -f '")
	format, _, closed := strings.Cut(rest, "' ./cmd/skein ./cmd/skein-plain ./cmd/skein-hook ./cmd/skein-engine)")
	if !found || !closed {
		t.Fatal("Taskfile.yml's hook-gate does not list the dependencies of the client and the Engine, cmd/skein's, cmd/skein-plain's, cmd/skein-hook's and cmd/skein-engine's, with cgo on")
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

// ciCallSkippedHolds is whether verdict's call-skipped input is exactly the negation of the gate in
// ci's own if: the one reads the call as skipped where the other does not run it, and no other.
func ciCallSkippedHolds(ciIf, callSkipped string) bool {
	gate, ok := strings.CutPrefix(strings.TrimSpace(ciIf), "${{ !github.event.repository.private && ")
	gate, ok2 := strings.CutSuffix(gate, " }}")
	return ok && ok2 && strings.TrimSpace(callSkipped) == "${{ !"+gate+" }}"
}

// test.yml's verdict passes only what was to run: it reads the call as skipped exactly where ci's
// gate does not run it (call-skipped, the gate's negation), so a skipped call is green only where
// none was due, and a failed or cancelled call, or one skipped when it was due, is red; a push to
// a ready drain without ci:full, whose call is skipped, fails in a step of its own first.
//
// What it costs when this fails: a drain's proof is green over a call that never ran, or red over
// one nothing asked for.
func TestTheVerdictPassesOnlyWhatWasToRun(t *testing.T) {
	t.Parallel()
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	verdict := strings.Join(jobs["verdict"], "\n")
	m := regexp.MustCompile(`(?m)^\s+call-skipped: (.+)$`).FindStringSubmatch(verdict)
	if m == nil {
		t.Fatal("test.yml's verdict hands birdtable/ci's verdict no call-skipped")
	}
	if !ciCallSkippedHolds(ciKey(jobs["ci"], "if"), m[1]) {
		t.Errorf("test.yml's verdict reads the call as skipped on something other than the negation of ci's gate:\n%s\n%s", ciKey(jobs["ci"], "if"), m[1])
	}
	// the planted breaks: a gate that lost its draft term, one not negated, and a different call
	ci := ciKey(jobs["ci"], "if")
	for name, call := range map[string]string{
		"a draft term lost": strings.Replace(m[1], " && github.event.pull_request.draft != true", "", 1),
		"not negated":       strings.Replace(m[1], "${{ !", "${{ ", 1),
		"another gate":      "${{ !(github.event_name == 'merge_group') }}",
		"none":              "",
	} {
		if ciCallSkippedHolds(ci, call) {
			t.Errorf("a call-skipped with %s was held to ci's gate", name)
		}
	}
	// a push to a ready drain without ci:full is red by birdtable/ci's input, not a step of its own
	if !strings.Contains(verdict, "drain-needs-label: ci:full") || strings.Contains(verdict, "run: |") {
		t.Error("test.yml's verdict does not fail a push to a ready drain without ci:full by drain-needs-label, or has a step of its own")
	}
	if !strings.Contains(verdict, ciVerdictNeeds) || ciKey(jobs["verdict"], "needs") != "[ci]" {
		t.Error("test.yml's verdict does not read the result of the call it needs")
	}
}

// test.yml's race jobs are go-lib's, one for each domain that holds a package of the race list
// (race-file): the list is a file of this repo's, and each package it names is a package of the
// tree that a domain row of gate/domains.txt places, so a job a domain can reach it.
//
// What it costs when this fails: a package of the race list is run by no job, and a data race in
// it reaches main under a green race check.
func TestTheRaceJobsHoldTheWholeRaceList(t *testing.T) {
	t.Parallel()
	if !strings.Contains(strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["ci"], "\n"), "race-file: gate/race.txt") {
		t.Error("test.yml's ci job gives go-lib no race-file: gate/race.txt, so no job runs the race list")
	}
	var rows []string
	for line := range strings.SplitSeq(readRepoFile(t, "gate/domains.txt"), "\n") {
		if f := strings.Fields(line); len(f) == 2 && !strings.HasPrefix(line, "#") {
			rows = append(rows, f[1])
		}
	}
	var listed int
	for l := range strings.SplitSeq(readRepoFile(t, "gate/race.txt"), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		listed++
		if !slices.ContainsFunc(rows, func(row string) bool {
			base, under := strings.CutSuffix(row, "/...")
			return l == base || under && strings.HasPrefix(l, base+"/")
		}) {
			t.Errorf("gate/race.txt names %s, which no row of gate/domains.txt places: no race job holds it", l)
		}
		if len(filesIn(t, func(rel string) bool { return goSource(rel) && path.Dir(rel) == l })) == 0 {
			t.Errorf("gate/race.txt names %s, which holds no Go file", l)
		}
	}
	if listed == 0 {
		t.Error("gate/race.txt names no package")
	}
}

// ciList is the JSON a workflow's input key holds as a folded block, `key: >-` and the lines under it
// to the one that ends in `]`, joined; empty when the workflow has no such input.
func ciList(wf, key string) string {
	var list []string
	in := false
	for line := range strings.SplitSeq(wf, "\n") {
		switch {
		case strings.TrimSpace(line) == key+": >-":
			in = true
		case in:
			list = append(list, strings.TrimSpace(line))
			if strings.HasSuffix(line, "]") {
				return strings.Join(list, " ")
			}
		}
	}
	return ""
}

// test.yml's no-test-packages are the tree's packages with no test files, all of them and no other:
// go-lib's test-counts holds any other package red when none of its tests passed, and refuses a
// listed one that is gone. So a package that gains its tests leaves the list in the same change, and
// a new one without any joins it.
//
// What it costs when this fails: a package keeps its exemption after it has tests, and the day
// they all skip the leg is green; or a new package with none passes every check on its builder's
// machine and turns the drain's hosted run red.
func TestTheNoTestPackagesHaveNoTests(t *testing.T) {
	t.Parallel()
	list := ciList(readRepoFile(t, ".github/workflows/test.yml"), "no-test-packages")
	listed := map[string]bool{}
	for _, p := range regexp.MustCompile(`"github\.com/birdtable/skein/([^"]+)"`).FindAllStringSubmatch(list, -1) {
		listed[p[1]] = true
	}
	if len(listed) == 0 {
		t.Fatal("test.yml's go-lib call names no no-test-packages")
	}
	goFiles, tests := map[string]int{}, map[string]int{}
	for rel, f := range repoTree(t) {
		dir := path.Dir(rel)
		switch {
		case !strings.HasSuffix(rel, ".go"), strings.Contains("/"+rel, "/testdata/"), strings.Contains("/"+rel, "/node_modules/"):
		case bytes.HasPrefix(f.Data, []byte("//go:build ignore\n")): // a program run by its file name, of no package
		case strings.HasSuffix(rel, "_test.go"):
			tests[dir]++
		default:
			goFiles[dir]++
		}
	}
	for p := range listed {
		if goFiles[p] == 0 || tests[p] > 0 {
			t.Errorf("test.yml's no-test-packages names %s, which has %d Go files and %d test files: want a package with none", p, goFiles[p], tests[p])
		}
	}
	for p := range goFiles {
		if tests[p] == 0 && !listed[p] {
			t.Errorf("%s has no _test.go and test.yml's no-test-packages does not name it, so the hosted run is red: give it a test, or add it to the list there and in long-runs.yml", p)
		}
	}
}

// The nightly-report action reads the ref it was loaded at from its own path, and says its ref input is
// deprecated on every run that still hands it one.
//
// What it costs when this fails: every night carries a notice for an input that does nothing, and a
// reader takes the commit it names for the one that ran.
func TestTheNightlyReportIsHandedNoRef(t *testing.T) {
	t.Parallel()
	report := strings.Join(ciJobs(readRepoFile(t, ".github/workflows/long-runs.yml"))["report"], "\n")
	if !strings.Contains(report, "uses: birdtable/ci/actions/nightly-report@main") {
		t.Fatal("long-runs.yml's report job does not call nightly-report at main")
	}
	if regexp.MustCompile(`(?m)^\s+ref:`).MatchString(report) {
		t.Error("long-runs.yml hands nightly-report a ref, which it ignores")
	}
}
