package repo

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The workflow runs on a manual run naming its tag, and on nothing else (the operator, 2 Dec
// 2026: a private repo runs no Actions job without a person starting it; it ran on a pushed
// tag too until then, #462); it holds no credential but its own token (privateCredential); every action is pinned to
// a full commit sha.
//
// What it costs when this fails: CI starts running on a push, against the operator's
// ruling, or a moved tag of an action runs in a job that can write releases.
func TestTheReleaseWorkflowRunsOnATagAndHoldsOnlyItsCredentials(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := string(b)
	// besides it, only the public repo's test and public-text runs, which ciWorkflows holds, and tag.yml, the caller that makes the release's tag (tagworkflow_test.go holds it)
	files, _ := filepath.Glob(filepath.Join("..", "..", "..", ".github", "workflows", "*"))
	for _, f := range files {
		if base := filepath.Base(f); base != "release.yml" && base != "tag.yml" && !slices.Contains(ciWorkflows(), base) {
			t.Errorf("a workflow besides the release's and %v: %s", ciWorkflows(), base)
		}
	}
	on := wf[strings.Index(wf, "\non:\n"):strings.Index(wf, "\npermissions:")]
	for _, trigger := range []string{"push:", "pull_request", "schedule", "branches", "workflow_run"} {
		if strings.Contains(on, trigger) {
			t.Errorf("the release workflow triggers on %s", trigger)
		}
	}
	for _, want := range []string{"workflow_dispatch:", "required: true"} {
		if !strings.Contains(on, want) {
			t.Errorf("the triggers lack %q:\n%s", want, on)
		}
	}
	if !strings.Contains(wf, "\npermissions:\n  contents: read\n") {
		t.Error("the workflow's token is not contents: read")
	}
	for _, c := range privateCredential(wf) {
		t.Errorf("release.yml holds a private credential, and every module it needs is public: %s", c)
	}
	// the drives: each way to a private repo, put back, is named
	for _, back := range []string{
		"      - uses: actions/create-github-app-token@0000000000000000000000000000000000000000\n",
		"  GOPRIVATE: github.com/acme/*\n",
		"          git config --global url.\"https://x@example.com/\".insteadOf \"https://example.com/\"\n",
		"          APP_KEY: ${{ secrets.APP_KEY }}\n",
		"    secrets: inherit\n",
	} {
		if len(privateCredential(wf+back)) == 0 {
			t.Errorf("the drive, %q put back: nothing named, so the test cannot tell", strings.TrimSpace(back))
		}
	}
	if want := "go tool -n -modfile=tools/hatch.mod hatch > /dev/null ||"; !strings.Contains(wf, want) {
		t.Errorf("the workflow does not fetch hatch first and fail by name: no %q", want)
	}
	// go mod download writes the graph's hashes into tools/*.sum, and hatch tag refuses a
	// checkout that is not clean: a step fetches a tool with go tool -n, which writes nothing
	for i, line := range strings.Split(wf, "\n") {
		if code := strings.TrimSpace(line); !strings.HasPrefix(code, "#") && strings.Contains(code, "go mod download") {
			t.Errorf("release.yml line %d downloads modules into the tag's checkout: %s", i+1, code)
		}
	}
	uses := regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*(\S+)`).FindAllStringSubmatch(wf, -1)
	if len(uses) == 0 {
		t.Fatal("no action used")
	}
	for _, m := range uses {
		if !regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40}$`).MatchString(m[1]) {
			t.Errorf("an action not pinned to a full sha: %s", m[1])
		}
	}
}

// privateCredential is each way text, a workflow, reaches past its own token: an app's token,
// a rewrite of a clone's address, GOPRIVATE, or a secret besides GITHUB_TOKEN; nil when none.
func privateCredential(text string) []string {
	var out []string
	for _, bad := range []string{"create-github-app-token", "insteadOf", "GOPRIVATE", "secrets: inherit", "secrets["} {
		if strings.Contains(text, bad) {
			out = append(out, bad)
		}
	}
	for _, m := range regexp.MustCompile(`secrets\.(\w+)`).FindAllStringSubmatch(text, -1) {
		if m[1] != "GITHUB_TOKEN" {
			out = append(out, m[0])
		}
	}
	return out
}

// B-673: the call tells GoReleaser the tag it builds (go-release.yml sets GORELEASER_CURRENT_TAG
// to its tag input, which is the run's tag), so a second tag on the same commit cannot rename
// the release. go-release.yml's own publish reads the release back and holds it to the tag.
//
// What it costs when this fails: a real tag's build is handed on under a test tag's name
// (v0.1.8, run 40942820733).
func TestTheReleaseWorkflowNamesTheTagItBuilds(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/release.yml")
	if got := callInput(wf, "tag"); got != "${{ inputs.tag }}" || strings.Contains(wf, "GORELEASER_CURRENT_TAG") {
		t.Errorf("the call builds the tag %q, or release.yml sets GORELEASER_CURRENT_TAG over the call's: want the run's tag, inputs.tag", got)
	}
}

// #913: release.yml checks out nothing, sets up no Go and fetches nothing: every job is the
// call's, and go-release.yml's own rules hold its checkouts to persist-credentials: false and its
// setup-go to cache: false. A failure names the workflow's line.
//
// What it costs when this fails: a token sits in .git/config while code from the tag runs, or a
// build reads a cache another run wrote.
func TestTheReleaseWorkflowKeepsNoTokenInGit(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/release.yml")
	for i, l := range strings.Split(wf, "\n") {
		if code := strings.TrimSpace(l); !strings.HasPrefix(code, "#") && regexp.MustCompile(`uses: actions/(checkout|setup-go|setup-node|cache)@|\bgit (fetch|pull|ls-remote|clone)\b`).MatchString(code) {
			t.Errorf("release.yml:%d: %s: the workflow's own jobs check out, build and fetch nothing; the call does", i+1, code)
		}
	}
}

// GoReleaser builds and publishes nothing itself (--skip=publish): the call holds the
// archives to checksums.txt and runs one before anything is staged. Every archive carries
// LICENSE, NOTICE and THIRD_PARTY_NOTICES, which the licences member writes before the build.
//
// What it costs when this fails: a release is published before its archives are checked, or an
// archive ships without the licences of what it links, or a stuck job runs for six hours.
func TestTheReleaseChecksItsArchivesBeforeItPublishes(t *testing.T) {
	t.Parallel()
	g := readRepoFile(t, ".goreleaser.yaml")
	if want := "    - env SKEIN_GATE_DIR=gate-goreleaser go tool -modfile=tools/task.mod task run IDS=licences\n"; !strings.Contains(g, want) {
		t.Errorf(".goreleaser.yaml lacks %q", want)
	}
	if files, want := archiveFiles([]byte(g)), []string{"README.md", "CHANGELOG.md", "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES", ".tools/engine/{{ .Os }}_{{ .Arch }}/skein-engine*"}; !slices.Equal(files, want) {
		t.Errorf(".goreleaser.yaml's archives carry %v, want %v", files, want)
	}
	wf := readRepoFile(t, ".github/workflows/release.yml")
	if build := callInput(wf, "build-command"); !strings.Contains(build, "release --clean --skip=publish") {
		t.Errorf("GoReleaser may publish in the call's build-command, before the archives are checked:\n%s", build)
	}
	check := callInput(wf, "check-command")
	for _, want := range []string{`hatch release check --dist "$DIST"`, `--run "skein_${v}_linux_amd64.tar.gz=skein"`, "-- version"} {
		if !strings.Contains(check, want) {
			t.Errorf("the archive check lacks %q:\n%s", want, check)
		}
	}
	// GoReleaser's nfpm block makes a .deb and an .rpm for each Linux arch and lists them in
	// checksums.txt, so the check names each one (a line it does not name is red), holds any
	// package in dist to a line, and the call stages them
	assets := strings.Fields(callInput(wf, "assets"))
	for _, ext := range []string{"deb", "rpm"} {
		for _, arch := range []string{"amd64", "arm64"} {
			if want := `"skein_${v}_linux_` + arch + "." + ext + `"`; !strings.Contains(check, want) {
				t.Errorf("the archive check does not name %s:\n%s", want, check)
			}
		}
		if want := "--held '*." + ext + "'"; !strings.Contains(check, want) {
			t.Errorf("the archive check does not hold every %s in dist to a line: no %s", ext, want)
		}
		if !slices.Contains(assets, "*."+ext) {
			t.Errorf("the call does not stage *.%s: assets are %v", ext, assets)
		}
	}
	// GoReleaser joins the engine jobs' skein-engine into the archives and packages, and the check
	// holds each one to carrying it before anything is staged
	if lines := strings.Split(check, "\n"); lines[len(lines)-1] != "go tool -modfile=tools/task.mod task release-carries" {
		t.Error("the call's check-command does not hold every archive and package to carrying skein-engine (task release-carries)")
	}
}

// A licence off the list stops the release, naming the module: the licences member, with a list
// that leaves BSD-3-Clause out, is red and names a module the binary links under it.
//
// What it costs when this fails: a release ships a module whose licence nobody allowed.
func TestALicenceOffTheListStopsTheRelease(t *testing.T) {
	t.Parallel()
	// it stops at the first target's check, before THIRD_PARTY_NOTICES is written, so the test
	// beside it that writes the file is not raced
	out, code := isolate.Exec(t, filepath.Join("..", "..", ".."), append(hostFreeEnv(), "LICENCES_ALLOWED=MIT,Apache-2.0"), "", "go", "tool", "-modfile=tools/task.mod", "task", "run", "IDS=licences", "OUT="+t.TempDir())
	if code == 0 || !strings.Contains(out, "Not allowed license 'BSD-3-Clause' found for library") || !strings.Contains(out, "a licence off the list") {
		t.Errorf("a list without BSD-3-Clause: exit %d\n%s\nwant a refusal naming each module under it", code, out)
	}
}

// The licences are read on every target GoReleaser builds (a review's finding): a module can be
// linked on one platform alone, as purego was, through gopsutil, on darwin, and a report read on
// the Linux runner alone left its licence out of the darwin archives. The licences member's TARGETS is
// .goreleaser.yaml's goos by goarch, and THIRD_PARTY_NOTICES holds a notice for every module
// go list says the binary links on any of them, each module once.
//
// What it costs when this fails: an archive ships a module without its licence text.
func TestTheLicencesAreReadOnEveryTargetTheReleaseBuilds(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	g, err := os.ReadFile(filepath.Join(root, ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	list := func(key string) []string {
		m := regexp.MustCompile(`(?m)^\s+` + key + `: \[([^\]]*)\]`).FindSubmatch(g)
		if m == nil {
			t.Fatalf(".goreleaser.yaml has no %s list", key)
		}
		return strings.Split(strings.ReplaceAll(string(m[1]), " ", ""), ",")
	}
	var want []string
	for _, o := range list("goos") {
		for _, a := range list("goarch") {
			want = append(want, o+"/"+a)
		}
	}
	tf, err := os.ReadFile(filepath.Join(root, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)\n  licences:\n.*?\n      TARGETS: ([^\n]*)\n`).FindSubmatch(tf)
	if m == nil {
		t.Fatal("the Taskfile's licences member sets no TARGETS")
	}
	got := strings.Fields(string(m[1]))
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the licences member's TARGETS is %v, and GoReleaser builds %v", got, want)
	}
	// run is the licences member, run alone, then go list for each target
	run := func(env []string, name string, args ...string) string {
		out, code := isolate.Exec(t, root, append(hostFreeEnv(), env...), "", name, args...)
		if code != 0 {
			t.Fatalf("%s %v: exit %d\n%s", name, args, code, out)
		}
		return out
	}
	run(nil, "go", "tool", "-modfile=tools/task.mod", "task", "run", "IDS=licences", "OUT="+t.TempDir())
	n, err := os.ReadFile(filepath.Join(root, "THIRD_PARTY_NOTICES"))
	if err != nil {
		t.Fatal(err)
	}
	heads := regexp.MustCompile(`(?m)^== (\S+) `).FindAllStringSubmatch(string(n), -1)
	noticed := func(mod string) bool {
		return slices.ContainsFunc(heads, func(h []string) bool { return h[1] == mod || strings.HasPrefix(h[1], mod+"/") })
	}
	// skein is built without cgo and skein-engine with it (task release-engine), so each is read
	// as it is built: with cgo, the files that link DuckDB's library are read once the engine reaches them
	programs := map[string]string{"./cmd/skein": "CGO_ENABLED=0", "./cmd/skein-engine": "CGO_ENABLED=1"}
	for _, target := range want {
		goos, arch, _ := strings.Cut(target, "/")
		for _, prog := range slices.Sorted(maps.Keys(programs)) {
			out := run([]string{"GOOS=" + goos, "GOARCH=" + arch, programs[prog]}, "go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}={{.Dir}}{{end}}{{end}}", prog)
			for _, line := range slices.Compact(slices.Sorted(slices.Values(strings.Fields(out)))) {
				mod, dir, _ := strings.Cut(line, "=")
				if strings.HasPrefix(mod, "github.com/birdtable/") {
					continue
				}
				if !noticed(mod) {
					t.Errorf("%s links %s on %s, and THIRD_PARTY_NOTICES holds no notice for it", prog, mod, target)
				}
				for _, f := range filesOwed(t, dir) {
					if b, err := os.ReadFile(f); err != nil || !strings.Contains(string(n), strings.TrimSpace(string(b))) {
						t.Errorf("THIRD_PARTY_NOTICES leaves out %s's %s (%v)", mod, filepath.Base(f), err)
					}
				}
			}
		}
	}
	// what DuckDB's library holds of other projects, which no module's files show
	if duck, err := os.ReadFile(filepath.Join(root, "tools", "notices-duckdb.txt")); err != nil || !strings.HasSuffix(string(n), string(duck)) {
		t.Errorf("THIRD_PARTY_NOTICES does not end with tools/notices-duckdb.txt, DuckDB's own licence files (%v)", err)
	}
	lines := regexp.MustCompile(`(?m)^== .*$`).FindAllString(string(n), -1)
	if len(lines) != len(slices.Compact(slices.Sorted(slices.Values(lines)))) {
		t.Error("THIRD_PARTY_NOTICES holds a module's notice more than once")
	}
}

// filesOwed is every NOTICE and licence file at a module's root, each of which
// THIRD_PARTY_NOTICES carries: go-licenses picks one, and the licences member appends the rest
// (bytefmt's NOTICE, go-udiff's LICENSE-MIT beside its LICENSE-BSD).
func filesOwed(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, pat := range []string{"NOTICE*", "LICENSE*", "LICENCE*", "COPYING*"} {
		m, err := filepath.Glob(filepath.Join(dir, pat))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range m {
			if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() {
				out = append(out, f)
			}
		}
	}
	return out
}

// A change to the program skein ships carries a change file: what this branch changes
// since it left main, read from git. A branch that left main before .changie.yaml existed is
// skipped, as it could not have written one; on main itself there is nothing to read. The rule
// itself is changeFileOwed, in changefile_test.go, read with no git.
//
// What it costs when this fails: a release's notes leave out a change a person running skein
// would notice, because nobody wrote it down when it was made.
func TestAChangeToTheProgramCarriesAChangeFile(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	git := func(args ...string) (string, int) {
		out, code := isolate.Exec(t, root, testkit.Clean(os.Environ()), "", "git", args...)
		return strings.TrimSpace(out), code
	}
	// a clone with no main to measure against (the release's checkout of a tag), and a branch
	// that left main before change files began, owe nothing: there is no change to read
	base, code := git("merge-base", "HEAD", "refs/remotes/origin/main")
	if code != 0 {
		t.Logf("no refs/remotes/origin/main, so no change to read: %s", base)
		return
	}
	if _, code := git("cat-file", "-e", base+":.changie.yaml"); code != 0 {
		t.Log("this branch left main before change files began, so it owes none")
		return
	}
	out, code := git("diff", "--name-only", "--no-renames", base+"...HEAD")
	if code != 0 {
		t.Fatalf("git diff %s...HEAD: exit %d\n%s", base, code, out)
	}
	if paths := strings.Fields(out); changeFileOwed(paths) {
		t.Errorf("this branch changes the program skein ships and adds no change file: write one in plain words (changie new), or a line of reason in .changes/none/<ticket>.md where a person running skein would notice nothing")
	}
}

// pageBeforeBuild is what in release.yml's call, text, leaves the page to be built inside
// GoReleaser's run, or not at all, each as a line of its own; nil when none. go-release.yml runs
// prebuild-command before build-command, in the same job.
func pageBeforeBuild(text string) []string {
	var out []string
	if !slices.Contains(strings.Split(callInput(text, "prebuild-command"), "\n"), "go tool -modfile=tools/task.mod task release-page") {
		out = append(out, "the call's prebuild-command does not build the page (task release-page)")
	}
	if !strings.HasPrefix(callInput(text, "build-command"), "SKEIN_PAGE_BUILT=1 ") {
		out = append(out, "the call's build-command does not set SKEIN_PAGE_BUILT, so goreleaser's before hook would build the page again")
	}
	return out
}

// B-719: every archive carries the view's page. The call builds it in prebuild-command, before
// build-command, which sets SKEIN_PAGE_BUILT, under which release-page, goreleaser's before
// hook, takes the page already built and refuses, building nothing, where there is none. The
// drives take the page's line out of prebuild-command, and SKEIN_PAGE_BUILT out of build-command.
//
// What it costs when this fails: an archive's skein view answers that it was built without its
// page, or GoReleaser's run rebuilds it unseen.
func TestTheReleaseBuildsThePageBeforeGoReleaser(t *testing.T) {
	t.Parallel()
	text := readRepoFile(t, ".github/workflows/release.yml")
	for _, p := range pageBeforeBuild(text) {
		t.Error(p)
	}
	tf := readRepoFile(t, "Taskfile.yml")
	if !regexp.MustCompile(`(?s)\n  release-page:\n.*?\{\{if \.SKEIN_PAGE_BUILT\}\}echo "release-page: [^"]*" >&2; exit 1\{\{else\}\}[^\n]*\n[^\n]*ci --prefix site`).MatchString(tf) {
		t.Error("release-page does not refuse, building nothing, when SKEIN_PAGE_BUILT is set: a missing page would be built inside GoReleaser's run")
	}
	page := "        go tool -modfile=tools/task.mod task release-page\n"
	if !strings.Contains(text, page) {
		t.Fatalf("no line reads %q, which the drive takes out", page)
	}
	if len(pageBeforeBuild(strings.Replace(text, page, "", 1))) == 0 {
		t.Error("the drive, no page line: nothing named, so the test cannot tell")
	}
	if len(pageBeforeBuild(strings.Replace(text, "build-command: SKEIN_PAGE_BUILT=1 ", "build-command: ", 1))) == 0 {
		t.Error("the drive, build-command without SKEIN_PAGE_BUILT: nothing named, so the test cannot tell")
	}
}

// permissionGrants reads the permissions: block that opens at indent (0 for the workflow's own,
// 4 for a job's) from lines, as scope: level; nil when there is none.
func permissionGrants(lines []string, indent int) map[string]string {
	pad := strings.Repeat(" ", indent)
	grants := map[string]string{}
	in, found := false, false
	for _, l := range lines {
		switch {
		case l == pad+"permissions:":
			in, found = true, true
		case in && (strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), "#")):
			// a blank or comment line sits inside the block and ends nothing
		case in && strings.HasPrefix(l, pad+"  ") && strings.Contains(l, ":"):
			k, v, _ := strings.Cut(strings.TrimSpace(l), ":")
			grants[k] = strings.TrimSpace(v)
		case in:
			in = false
		}
	}
	if !found {
		return nil
	}
	return grants
}

// release.yml's token is contents: read and actions: read, and its one job, the call of
// go-release.yml, adds contents: write (it publishes the release) and actions: read (it reads the
// runs it proves the tag by) and nothing else: no id-token, packages or other write.
//
// What it costs when this fails: the call that can write releases also writes what it was never
// meant to, and the shared workflow's own permission rule is the only thing that stops it.
func TestTheReleaseCallHoldsContentsWriteAndActionsReadAlone(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/release.yml")
	lines := strings.Split(wf, "\n")
	if got, want := permissionGrants(lines, 0), map[string]string{"contents": "read", "actions": "read"}; !maps.Equal(got, want) {
		t.Errorf("release.yml's token is %v, want %v", got, want)
	}
	jobs := ciJobs(wf)
	if len(jobs) != 1 {
		t.Fatalf("release.yml has %d jobs, want the one call", len(jobs))
	}
	for name, job := range jobs {
		if got, want := permissionGrants(job, 4), map[string]string{"contents": "write", "actions": "read"}; !maps.Equal(got, want) {
			t.Errorf("release.yml's job %s holds %v, want %v", name, got, want)
		}
	}
	// the reader sees an added grant and a missing block, so a pass above is not a blind one
	extra := []string{"    permissions:", "      contents: write", "      actions: read", "      id-token: write", "    uses: x"}
	if maps.Equal(permissionGrants(extra, 4), map[string]string{"contents": "write", "actions": "read"}) {
		t.Error("an id-token: write line goes unread: the test cannot tell")
	}
	// a blank or comment line inside the block hides no grant after it
	spaced := []string{"    permissions:", "      contents: write", "", "      # why", "      id-token: write", "    uses: x"}
	if got := permissionGrants(spaced, 4); got["id-token"] != "write" {
		t.Errorf("a grant after a blank or comment line is hidden: read %v", got)
	}
	if permissionGrants([]string{"    uses: x"}, 4) != nil {
		t.Error("a job with no permissions: block reads as holding one: the test cannot tell")
	}
}
