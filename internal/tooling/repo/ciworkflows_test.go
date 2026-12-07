package repo

import (
	"os"
	"path"
	"path/filepath"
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
	return []string{"test.yml", "long-runs.yml", "public-text.yml", "module.yml", "go-live.yml", "weekly-hunt.yml", "flake-hunt.yml"}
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
	if name == "weekly-hunt.yml" {
		return weeklyGuards()
	}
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
		if !regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40}$`).MatchString(m[1]) && !strings.HasPrefix(m[1], "./.github/actions/") {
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
// every package, each only on its label, and ci:full never runs macOS. A pull request's run starts when it is labelled or marked
// ready, never on an open or a push.
//
// What it costs when this fails: every draft fills the Actions list with a run that skips itself,
// every pull request waits on Windows and macOS runners and every
// package under race, a push to main tests the tree its drain already proved, or main gets a tree
// nothing proved and nothing says so.
func TestTheTestWorkflowRunsEachStageWhereItFindsSomething(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/test.yml")
	on := wf[strings.Index(wf, "\non:\n"):strings.Index(wf, "\nconcurrency:")]
	for _, want := range []string{"types: [labeled, ready_for_review]", "merge_group:", "branches: [main]", "tags: ['v*']"} {
		if !strings.Contains(on, want) {
			t.Errorf("test.yml's triggers lack %q:\n%s", want, on)
		}
	}
	if strings.Contains(on, "workflow_dispatch") {
		t.Error("test.yml runs by hand: the runs by hand are a pull request's labels and long-runs.yml")
	}
	jobs := ciJobs(wf)
	for job, want := range map[string]string{
		"changes":      "contains(github.event.pull_request.labels.*.name, 'ci:full') || (startsWith(github.head_ref, 'drain-') && github.event.pull_request.draft != true)",
		"test":         "needs.changes.outputs.test == 'true'",
		"shard":        "needs.changes.outputs.test == 'true'",
		"race":         "needs.changes.outputs.test == 'true'",
		"race-shard":   "needs.changes.outputs.test == 'true'",
		"proof-build":  "startsWith(github.head_ref, 'drain-')",
		"proof-page":   "startsWith(github.head_ref, 'drain-')",
		"proof-linked": "startsWith(github.head_ref, 'drain-')",
		"static":       "needs.changes.outputs.static == 'true'",
		"docs":         "needs.changes.outputs.docs == 'true'",
		"proof":        "startsWith(github.head_ref, 'drain-')",
		"proved":       "startsWith(github.head_ref, 'drain-')",
		"verdict":      "github.event_name == 'push' && startsWith(github.ref, 'refs/tags/')",
		"os":           "'ci:os'",
		"os-shard":     "'ci:os'",
		"race-all":     "'ci:race-all'",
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
	for _, job := range []string{"shard", "race-shard", "static", "docs", "os-shard"} {
		if ciKey(jobs[job], "needs") != "[changes]" {
			t.Errorf("test.yml's job %s does not wait on changes", job)
		}
	}
	for _, job := range []string{"proof", "race-all"} {
		if !strings.Contains(ciKey(jobs[job], "if"), "'ci:full'") {
			t.Errorf("test.yml's job %s does not run on ci:full", job)
		}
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
	// the shards that run are the ones changes.sh found a share of the selection in
	if !strings.Contains(strings.Join(jobs["shard"], "\n"), "fromJSON(needs.changes.outputs.shards)") {
		t.Error("test.yml's shard job does not take its matrix from the changes job's shards")
	}
	// test stands for the shards, the race run and the hook gate: it runs when they fail, which a skipped check
	// would pass, and it fails then.
	if ciKey(jobs["test"], "needs") != "[changes, shard, race, hook-gate]" || !strings.Contains(ciKey(jobs["test"], "if"), "always()") {
		t.Error("test.yml's test job does not stand for the shards and the race run, whatever they end in")
	}
	if race := strings.Join(jobs["race-shard"], "\n"); !strings.Contains(race, "done < gate/race.txt") || strings.Contains(race, "-race -count=1 -timeout 20m ./...") {
		t.Error("test.yml's race job does not run the race list alone under the race detector")
	}
	// race and proof stand for their parts as test does: they run when one fails or is cancelled,
	// and pass on success alone.
	for job, needs := range map[string]string{"race": "[changes, race-shard]", "proof": "[changes, proof-build, proof-page, proof-linked]"} {
		if ciKey(jobs[job], "needs") != needs || !strings.Contains(ciKey(jobs[job], "if"), "always()") {
			t.Errorf("test.yml's job %s does not stand for %s, whatever they end in", job, needs)
		}
	}
	if !strings.Contains(strings.Join(jobs["race"], "\n"), `[ "$RESULTS" = success ] || exit 1`) ||
		!strings.Contains(strings.Join(jobs["proof"], "\n"), `[ "$RESULTS" = "success success success" ] || exit 1`) {
		t.Error("test.yml's race or proof passes on something other than every part's success")
	}
	// every check the proof ran as one job runs in a part of it
	for job, want := range map[string]string{
		"proof-build":  "target: [darwin/amd64, darwin/arm64, linux/amd64, linux/arm64, freebsd/amd64, freebsd/arm64, windows/amd64, windows/arm64]",
		"proof-page":   "task run IDS=page-tests TESTALL=1 FULL=1 SKEIN_VERIFY=all",
		"proof-linked": "task run IDS=linked-tmp TESTALL=1 FULL=1 SKEIN_VERIFY=all",
	} {
		if !strings.Contains(strings.Join(jobs[job], "\n"), want) {
			t.Errorf("test.yml's job %s lacks %q", job, want)
		}
	}
	if ciKey(jobs["proved"], "needs") != "[test, static, proof]" {
		t.Error("test.yml's proved does not wait on test, static and proof")
	}
	verdict := strings.Join(jobs["verdict"], "\n")
	for _, want := range []string{"actions: read", "name=proved-tree-$tree", `.head_repository.full_name == $repo`, `.conclusion == "success"`, `startswith("drain-")`} {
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
// holds that itself in its own if; main's push runs the cache job alone.
//
// What it costs when this fails: every push to a builder's pull request takes the org's runners
// for a run the drain repeats on the same code, and the drains wait behind them.
func TestTheTestWorkflowRunsForADrainNotABuildersPullRequest(t *testing.T) {
	t.Parallel()
	jobs := ciJobs(readRepoFile(t, ".github/workflows/test.yml"))
	const gate = "(github.event_name == 'merge_group' || (github.event_name == 'pull_request' && (contains(github.event.pull_request.labels.*.name, 'ci:full') || (startsWith(github.head_ref, 'drain-') && github.event.pull_request.draft != true))))"
	if !strings.Contains(ciKey(jobs["changes"], "if"), gate) {
		t.Errorf("test.yml's changes job runs beyond a drain, the merge queue and ci:full: %s", ciKey(jobs["changes"], "if"))
	}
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
			if !slices.ContainsFunc(ciTerms(cond), func(term string) bool {
				return term == "needs.changes.result == 'success'" || term == "needs.changes.result != 'skipped'" || strings.HasPrefix(term, "needs.changes.outputs.")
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

// test.yml's static job vets and lints the selection through gate lintdirs, for each system it
// builds for. A scoped selection names a folder whose every file is //go:build cgo, and vet and
// golangci-lint stop on it ("build constraints exclude all Go files") where cgo is off.
//
// What it costs when this fails: a pull request that touches an engine package goes red on the
// hosted static job though nothing in it is wrong.
func TestTheStaticJobDropsFoldersThatHoldNoFileForTheBuild(t *testing.T) {
	t.Parallel()
	static := strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["static"], "\n")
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
// Windows and macOS, arm and Intel, race on every package, the store's writer for five minutes,
// the suite three times shuffled, fuzz, the journeys in WebKit and Chromium, the vulnerabilities,
// the licences, every commit's secrets and the release dry run, skein-engine built on each
// system's runner and joined, twice, and the two passes compared, reported on the standing issue.
//
// What it costs when this fails: what a pull request and a drain leave out is left out
// everywhere, and a Windows or macOS break waits for a user to find it.
func TestTheLongRunsRunWhatThePullRequestsLeaveOut(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/long-runs.yml")
	for _, want := range []string{
		"schedule:", "workflow_dispatch:",
		"os: [windows-latest, macos-latest, macos-26-intel]",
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
// on a draft all the same, reads an edit of the title or body, and a newer run cancels the one it
// supersedes; the long runs never cancel a drain's.
//
// What it costs when this fails: a drain being put together holds the organisation's runners
// while the heads to be proved wait, a ready drain is never tested, a ci:full head is never tested
// while it is a draft, a draft publishes text nothing read, or an edit that checks nothing cancels
// the run that was checking.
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
	for file, wants := range map[string][]string{
		"long-runs.yml": {"\n  group: long-runs-${{ github.ref }}\n  cancel-in-progress: ${{ !startsWith(github.head_ref, 'drain-') }}\n"},
		"public-text.yml": {
			"github.event.action == 'edited' && !github.event.changes.title && !github.event.changes.body && format('-unread-{0}', github.run_id)",
			"\n  cancel-in-progress: true\n",
			"(github.event.action != 'edited' || github.event.changes.title || github.event.changes.body) }}\n",
		},
		"test.yml": {
			"&& format('test-{0}', github.ref)\n",
			"contains(github.event.pull_request.labels.*.name, 'ci:full') && 'ci-full'\n",
			"\n  cancel-in-progress: ${{ github.event_name == 'pull_request' && startsWith(github.head_ref, 'drain-') }}\n",
			"\n  queue: ${{ github.event_name == 'pull_request' && !startsWith(github.head_ref, 'drain-') && 'max' || 'single' }}\n",
		},
	} {
		text := readRepoFile(t, ".github/workflows/"+file)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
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

// TestEachShardRowNamesAPackage keeps gate/shards.txt to what test.yml's shards can run: a row's
// shard is 1 to 4 and its path is a folder with Go files, so a package that moves is not left
// pinned to nothing.
func TestEachShardRowNamesAPackage(t *testing.T) {
	t.Parallel()
	top := root(t)
	body, err := os.ReadFile(filepath.Join(top, "gate", "shards.txt"))
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for line := range strings.SplitSeq(string(body), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		rows++
		if len(f) != 2 || len(f[0]) != 1 || f[0] < "1" || f[0] > "4" {
			t.Errorf("gate/shards.txt: %q is not \"<1 to 4> <path>\"", line)
			continue
		}
		files, _ := filepath.Glob(filepath.Join(top, f[1], "*.go"))
		if len(files) == 0 {
			t.Errorf("gate/shards.txt names %s, which holds no Go package", f[1])
		}
	}
	if rows == 0 {
		t.Error("gate/shards.txt pins no package")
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
	format, _, closed := strings.Cut(rest, "' ./cmd/skein)")
	if !found || !closed {
		t.Fatal("Taskfile.yml's hook-gate does not list cmd/skein's dependencies with cgo on")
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

// test.yml's two race shards run, between them, every package the one race job ran, none twice:
// the job's own script is run for each shard, with a go that only says what it was given.
//
// What it costs when this fails: a package of the race list is run by neither shard, and a data
// race in it reaches main under a green race check.
func TestTheRaceShardsHoldTheWholeRaceList(t *testing.T) {
	t.Parallel()
	_, script, found := strings.Cut(strings.Join(ciJobs(readRepoFile(t, ".github/workflows/test.yml"))["race-shard"], "\n"), "SHARD: ${{ matrix.shard }}\n        run: |\n")
	if !found {
		t.Fatal("test.yml's race-shard has no script over its shard")
	}
	var list []string
	for l := range strings.SplitSeq(readRepoFile(t, "gate/race.txt"), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			list = append(list, "./"+l)
		}
	}
	run := func(shard, full, reached string) []string {
		out, code := isolate.Exec(t, root(t), []string{"PATH=" + os.Getenv("PATH"), "SHARD=" + shard, "FULL=" + full, "RACE=" + reached}, "",
			"bash", "-c", "set -euo pipefail\ngo() { printf '%s\\n' \"$@\"; }\n"+script)
		if code != 0 {
			t.Fatalf("race shard %s: exit %d:\n%s", shard, code, out)
		}
		return slices.DeleteFunc(strings.Fields(out), func(w string) bool { return !strings.HasPrefix(w, "./") })
	}
	for name, c := range map[string]struct {
		full, reached string
		want          []string
	}{
		"the whole tree": {full: "true", want: list},
		"a selection":    {full: "false", reached: "./internal/cli/cmd ./internal/index", want: []string{"./internal/cli/cmd", "./internal/index"}},
		"nothing":        {full: "false"},
	} {
		got := append(run("1", c.full, c.reached), run("2", c.full, c.reached)...)
		slices.Sort(got)
		want := slices.Sorted(slices.Values(c.want))
		if !slices.Equal(got, want) {
			t.Errorf("%s: the two shards run %q, want %q", name, got, want)
		}
	}
}
