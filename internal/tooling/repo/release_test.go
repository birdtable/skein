package repo

import (
	"cmp"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// #462, B-625, #3457: the workflow's guard refuses, naming the reason, a tag that is not vX.Y.Z
// or a release candidate of one, vX.Y.Z-rc.N, which it says is a pre-release,
// one hatch tag --tagged refuses (lightweight, or not on main), and a version with no change
// notes batched or not changie's latest, before anything is built; it lets through a release
// tag and a test tag, and says which, with the version. The step's shell is run as the runner's
// bash -e runs it, with a go that answers for hatch and changie. A refusal sets no output.
// hatch is handed the workspace by --dir, an absolute path: its default "." is refused by
// go-gitrun as not an absolute, clean path, so every release refused (birdtable/hatch#95).
//
// What it costs when this fails: a mistyped or stray tag builds and publishes a release nobody
// wrote notes for, from a commit main never held.
func TestTheGuardRefusesATagThatIsNotARelease(t *testing.T) {
	t.Parallel()
	step := workflowRun(t, "Refuse a tag that is not a release")
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".changes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".changes", "v0.2.0.md"), []byte("## v0.2.0 (30 October 2026)\n\nA feature.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".changes", "v0.3.0-rc.1.md"), []byte("## v0.3.0-rc.1 (30 October 2026)\n\nA feature.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// go tool -modfile=tools/<tool>.mod <tool> ...: hatch refuses a --dir that is not absolute, as
	// go-gitrun does, and otherwise exits as HATCH says; changie prints LATEST
	goStub := "#!/bin/sh\ncase \"$3\" in hatch)\n" +
		"  d=; p=; for a in \"$@\"; do [ \"$p\" = --dir ] && d=$a; p=$a; done\n" +
		"  case \"$d\" in /*) exit \"${HATCH:-0}\" ;; esac\n" +
		"  echo \"hatch: --dir '$d' is not an absolute, clean path\" >&2; exit 1 ;;\n" +
		"changie) echo \"$LATEST\" ;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(goStub), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "output")
	for _, c := range []struct{ tag, hatch, latest, want, workspace string }{
		{"v0.2.0", "0", "v0.2.0", "mode=release\nversion=v0.2.0\nprerelease=false\n", dir},
		{"v0.2.0-ci-test", "0", "v0.2.0", "mode=test\nversion=v0.2.0\nprerelease=false\n", dir},
		{"v0.3.0-rc.1", "0", "v0.3.0-rc.1", "mode=release\nversion=v0.3.0-rc.1\nprerelease=true\n", dir},
		{"v0.3.0-rc.1-ci-test", "0", "v0.3.0-rc.1", "mode=test\nversion=v0.3.0-rc.1\nprerelease=true\n", dir},
		{"v0.2", "0", "v0.2.0", "is not vX.Y.Z", dir},
		{"v0.3.0-beta.1", "0", "v0.3.0-beta.1", "v0.3.0-beta.1 is not vX.Y.Z or vX.Y.Z-rc.N", dir},
		{"v0.2.0", "1", "v0.2.0", "is not an annotated tag on main", dir},
		{"v0.3.0", "0", "v0.3.0", "no change notes for v0.3.0", dir},
		{"v0.2.0", "0", "v0.1.1", "changie's latest is v0.1.1, not v0.2.0", dir},
		// the control: hatch handed "." refuses, as go-gitrun does (birdtable/hatch#95)
		{"v0.2.0", "0", "v0.2.0", "--dir '.' is not an absolute, clean path", "."},
	} {
		_ = os.Remove(out)
		o, code := isolate.Exec(t, dir, []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "GITHUB_OUTPUT=" + out, "GITHUB_WORKSPACE=" + c.workspace, "TAG=" + c.tag, "HATCH=" + c.hatch, "LATEST=" + c.latest}, "", "bash", "-e", "-c", step)
		got, _ := os.ReadFile(out)
		if strings.HasPrefix(c.want, "mode=") {
			if code != 0 || string(got) != c.want {
				t.Errorf("%s: exit %d, output %q, want %q\n%s", c.tag, code, got, c.want, o)
			}
			continue
		}
		if code == 0 || !strings.Contains(o, "refused: ") || !strings.Contains(o, c.want) || len(got) > 0 {
			t.Errorf("%s: exit %d, output %q\n%s\nwant a refusal naming %q and no output", c.tag, code, got, o, c.want)
		}
	}
}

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
	// besides it, only the public repo's test and public-text runs, which ciWorkflows holds
	files, _ := filepath.Glob(filepath.Join("..", "..", "..", ".github", "workflows", "*"))
	for _, f := range files {
		if base := filepath.Base(f); base != "release.yml" && !slices.Contains(ciWorkflows(), base) {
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
	if !strings.Contains(wf, "permissions:\n  contents: write\n") {
		t.Error("the token is not contents: write")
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

// workflowRun is the `run:` script of the workflow's step called name, as the runner's bash
// is given it.
func workflowRun(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "- name: "+name {
			continue
		}
		var run []string
		in := false
		for _, l := range lines[i+1:] {
			trim := strings.TrimSpace(l)
			switch {
			case strings.HasPrefix(trim, "- "):
				return strings.Join(run, "\n")
			case trim == "run: |":
				in = true
			case in && (l == "" || strings.HasPrefix(l, "          ")):
				run = append(run, strings.TrimPrefix(l, "          "))
			case in:
				return strings.Join(run, "\n")
			}
		}
		return strings.Join(run, "\n")
	}
	t.Fatalf("no step %q", name)
	return ""
}

// Nothing is published without a mode the guard gave, and what is published carries the
// version's change notes, .changes/<version>.md without its heading, word for word: the publish
// step's shell is run with a gh that records what it was asked. The first run of the guard's
// control showed `echo "mode=$(guard)"` takes echo's status, so a refusal was swallowed.
//
// What it costs when this fails: a tag the guard refused is published, or a release is published
// with no notes, as v0.1.9 to v0.1.11 were (#3440).
func TestAReleaseIsPublishedOnlyWithAModeAndItsChangeNotes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	notes := filepath.Join(dir, "notes")
	gh := "#!/bin/sh\necho \"$*\" >> " + calls + "\nwhile [ $# -gt 0 ]; do [ \"$1\" = --notes-file ] && cp \"$2\" " + notes + "; shift; done\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".changes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".changes", "v0.2.0.md"), []byte("## v0.2.0 (30 October 2026)\n\nA feature.\n\n- **One.** Words.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	step := workflowRun(t, "Publish")
	run := func(mode string, pre ...string) (string, int) {
		return isolate.Exec(t, dir, []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "RUNNER_TEMP=" + dir, "TAG=v0.2.0-ci-test", "VERSION=v0.2.0", "MODE=" + mode, "PRERELEASE=" + cmp.Or(strings.Join(pre, ""), "false")}, "", "bash", "-e", "-c", step)
	}
	for _, mode := range []string{"", "refused", "TEST"} {
		if out, code := run(mode); code == 0 || !strings.Contains(out, "no release mode from the guard") {
			t.Errorf("MODE=%q: exit %d\n%s", mode, code, out)
		}
	}
	if b, _ := os.ReadFile(calls); len(b) > 0 {
		t.Errorf("publishing started without a mode: %q", b)
	}
	if out, code := run("test"); code != 0 {
		t.Fatalf("MODE=test: exit %d\n%s", code, out)
	}
	b, _ := os.ReadFile(calls)
	if !strings.Contains(string(b), "release create v0.2.0-ci-test --verify-tag") || !strings.Contains(string(b), "--draft") || strings.Contains(string(b), "--prerelease") {
		t.Errorf("a test tag was not published as a draft of its own tag, and not a pre-release: %q", b)
	}
	// a release candidate is published as a pre-release, which GitHub never marks latest; with no
	// word from the guard nothing is published
	_ = os.Remove(calls)
	if out, code := run("test", "maybe"); code == 0 || !strings.Contains(out, "did not say whether") {
		t.Errorf("PRERELEASE=maybe: exit %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(calls); len(b) > 0 {
		t.Errorf("publishing started with no pre-release answer: %q", b)
	}
	if out, code := run("test", "true"); code != 0 {
		t.Fatalf("PRERELEASE=true: exit %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), "--prerelease") {
		t.Errorf("a release candidate was not published as a pre-release: %q", b)
	}
	if got, _ := os.ReadFile(notes); string(got) != "A feature.\n\n- **One.** Words.\n" {
		t.Errorf("the notes are %q, want the change notes without their heading", got)
	}
}

// B-673: the workflow tells GoReleaser the tag it builds, so a second tag on the same commit
// cannot rename the release, and a last step fails the run unless the release is the one asked
// for: named for the tag, a draft only for a test tag, with nine assets. The step's shell is
// run here with a gh that answers with a made-up list of releases.
//
// What it costs when this fails: a real tag's build is published under a test tag's name, and
// the run still passes (v0.1.8, run 40942820733).
func TestTheReleaseWorkflowNamesTheTagItBuildsAndChecksWhatItPublished(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "          GORELEASER_CURRENT_TAG: ${{ env.TAG }}\n") {
		t.Error("the build step does not set GORELEASER_CURRENT_TAG to the tag")
	}
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	dir := t.TempDir()
	list := filepath.Join(dir, "list.json")
	gh := "#!/bin/sh\ncat " + list + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(gh), 0o755); err != nil { //nolint:gosec // a stub, to run
		t.Fatal(err)
	}
	step := workflowRun(t, "The release is the one asked for")
	assets := func(n int) string { return strings.TrimSuffix(strings.Repeat(`{"name":"a"},`, n), ",") }
	rel := func(tag string, draft bool, n int, pre ...bool) string {
		return `{"tag_name":"` + tag + `","draft":` + strconv.FormatBool(draft) + `,"prerelease":` + strconv.FormatBool(len(pre) > 0 && pre[0]) + `,"assets":[` + assets(n) + `]}`
	}
	for _, c := range []struct {
		name, tag, mode, releases, want string
	}{
		{"a real tag, public, nine assets", "v0.2.0", "release", rel("v0.2.0", false, 9), ""},
		{"a release candidate, a pre-release", "v0.3.0-rc.1", "release", rel("v0.3.0-rc.1", false, 9, true), ""},
		{"a release candidate not marked a pre-release", "v0.3.0-rc.1", "release", rel("v0.3.0-rc.1", false, 9), "prerelease=false, want prerelease=true"},
		{"a release marked a pre-release", "v0.2.0", "release", rel("v0.2.0", false, 9, true), "prerelease=true, want prerelease=false"},
		{"a test tag, draft, nine assets", "v0.2.0-ci-test", "test", rel("v0.2.0-ci-test", true, 9), ""},
		{"the other tag's name was published", "v0.2.0", "release", rel("v0.2.0-ci-test", false, 9), "no release named v0.2.0"},
		{"no release", "v0.2.0", "release", "", "no release named v0.2.0"},
		{"a real tag as a draft", "v0.2.0", "release", rel("v0.2.0", true, 9), "draft=true, want draft=false"},
		{"a test tag made public", "v0.2.0-ci-test", "test", rel("v0.2.0-ci-test", false, 9), "draft=false, want draft=true"},
		{"the archives alone", "v0.2.0", "release", rel("v0.2.0", false, 5), "has 5 assets, want 9"},
	} {
		if err := os.WriteFile(list, []byte("["+c.releases+"]"), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-e", "-c", step)
		cmd.Dir = dir
		pre := strconv.FormatBool(strings.Contains(c.tag, "-rc."))
		cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "TAG=" + c.tag, "MODE=" + c.mode, "PRERELEASE=" + pre, "GITHUB_REPOSITORY=acme/skein"}
		out, err := cmd.CombinedOutput()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: failed: %v\n%s", c.name, err, out)
		case c.want != "" && (err == nil || !strings.Contains(string(out), c.want)):
			t.Errorf("%s: %v\n%s, want a failure naming %q", c.name, err, out, c.want)
		}
	}
}

// #913: the release job's token can write releases, so the checkout uses it and does not keep
// it (persist-credentials: false), every setup-go step builds with no cache, and nothing in the
// job fetches: the checkout's fetch-depth 0 has fetched main, and the one step about it only
// checks refs/remotes/origin/main is there, by name, run here against a repo with it and one
// without. A failure names the workflow's line.
//
// What it costs when this fails: the contents: write token sits in .git/config while go test,
// make race and make accept run code from the tag, or the build that publishes takes what a
// cache another run wrote holds.
func TestTheReleaseWorkflowKeepsNoTokenInGit(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	// with is the key: value lines of the step whose uses: is at line i, with their line numbers.
	with := func(i int) map[string]int {
		keys := map[string]int{}
		for j := i + 1; j < len(lines); j++ {
			l := lines[j]
			if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "      - ") {
				break
			}
			if k, _, ok := strings.Cut(strings.TrimSpace(l), ":"); ok {
				keys[k] = j
			}
		}
		return keys
	}
	value := func(j int) string {
		_, v, _ := strings.Cut(lines[j], ":")
		v, _, _ = strings.Cut(v, "#")
		return strings.TrimSpace(v)
	}
	// readOnly says whether the job the line at i sits in has a read-only token: the guard keeps
	// its token for hatch to ask the remote, and can write nothing with it.
	readOnly := func(i int) bool {
		for j := i; j >= 0; j-- {
			if regexp.MustCompile(`^  [\w-]+:$`).MatchString(lines[j]) {
				for k := j + 1; k < i; k++ {
					if strings.TrimSpace(lines[k]) == "contents: read" {
						return true
					}
				}
				return false
			}
		}
		return false
	}
	checkouts, gos := 0, 0
	for i, l := range lines {
		switch {
		case strings.Contains(l, "uses: actions/checkout@"):
			checkouts++
			j, ok := with(i)["persist-credentials"]
			switch {
			case !ok:
				t.Errorf("release.yml:%d: the checkout keeps the job's token in the git config: set persist-credentials: false", i+1)
			case value(j) != "false" && !readOnly(i):
				t.Errorf("release.yml:%d: persist-credentials: %s keeps a token that can write releases in the git config: want false", j+1, value(j))
			}
		// birdtable/ci's validate-sha takes the place of the verdict job's checkout, and keeps no
		// credential itself (persist-credentials: false in its own checkout)
		case strings.Contains(l, "uses: birdtable/ci/actions/validate-sha@"):
			checkouts++
		case strings.Contains(l, "uses: actions/setup-go@"):
			gos++
			if j, ok := with(i)["cache"]; !ok {
				t.Errorf("release.yml:%d: setup-go caches by default: set cache: false in the job that publishes", i+1)
			} else if value(j) != "false" {
				t.Errorf("release.yml:%d: cache: %s builds the release from a cache: want false", j+1, value(j))
			}
		case regexp.MustCompile(`\bgit (fetch|pull|ls-remote)\b`).MatchString(l):
			t.Errorf("release.yml:%d: %s: with no credential kept, the job fetches nothing", i+1, strings.TrimSpace(l))
		}
	}
	if checkouts != 8 || gos != 6 {
		t.Errorf("%d checkouts and %d setup-go steps, want a checkout (or validate-sha's) in each of the eight jobs and setup-go in the guard, engine, build, rebuild, install and os", checkouts, gos)
	}

}

// #3457: GoReleaser builds and publishes nothing itself (--skip=publish): the workflow holds the
// archives to checksums.txt and runs one before it publishes them. Every archive carries LICENSE,
// NOTICE and THIRD_PARTY_NOTICES, which the licences member writes before the build, and every job has
// a time limit.
//
// What it costs when this fails: a release is published before its archives are checked, or an
// archive ships without the licences of what it links, or a stuck job runs for six hours.
func TestTheReleaseChecksItsArchivesBeforeItPublishes(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	g, err := os.ReadFile(filepath.Join(root, ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "    - env SKEIN_GATE_DIR=gate-goreleaser go tool -modfile=tools/task.mod task run IDS=licences\n"; !strings.Contains(string(g), want) {
		t.Errorf(".goreleaser.yaml lacks %q", want)
	}
	if files, want := archiveFiles(g), []string{"README.md", "CHANGELOG.md", "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES", ".tools/engine/{{ .Os }}_{{ .Arch }}/skein-engine*"}; !slices.Equal(files, want) {
		t.Errorf(".goreleaser.yaml's archives carry %v, want %v", files, want)
	}
	for _, step := range []string{"Build", "Build again"} {
		if build := workflowRun(t, step); !strings.Contains(build, "release --clean --skip=publish") {
			t.Errorf("GoReleaser may publish in %s, before the archives are checked:\n%s", step, build)
		}
	}
	check := workflowRun(t, "The archives hold and one runs")
	for _, want := range []string{"hatch release check --dist dist", `--run "skein_${v}_linux_amd64.tar.gz=skein"`, "-- version"} {
		if !strings.Contains(check, want) {
			t.Errorf("the archive check lacks %q:\n%s", want, check)
		}
	}
	// GoReleaser's nfpm block makes a .deb and an .rpm for each Linux arch and lists them in
	// checksums.txt, so the check names each one (a line it does not name is red), holds any
	// package in dist to a line, and the upload and the publish carry them
	for _, ext := range []string{"deb", "rpm"} {
		for _, arch := range []string{"amd64", "arm64"} {
			if want := `"skein_${v}_linux_` + arch + "." + ext + `"`; !strings.Contains(check, want) {
				t.Errorf("the archive check does not name %s:\n%s", want, check)
			}
		}
		if want := "--held '*." + ext + "'"; !strings.Contains(check, want) {
			t.Errorf("the archive check does not hold every %s in dist to a line: no %s", ext, want)
		}
	}
	wf, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"deb", "rpm"} {
		if want := "dist/*." + ext; strings.Count(string(wf), want) != 2 {
			t.Errorf("release.yml does not upload and publish %s once each", want)
		}
	}
	// GoReleaser joins the engine jobs' skein-engine into the archives and packages, and build
	// holds each one to carrying it before anything is uploaded
	if !strings.Contains(string(wf), "      - name: Every archive and package carries skein-engine\n        run: go tool -modfile=tools/task.mod task release-carries\n") {
		t.Error("release.yml's build does not hold every archive and package to carrying skein-engine (task release-carries)")
	}
	jobs := regexp.MustCompile(`(?m)^  ([\w-]+):\n((?:    .*\n|\n)*)`).FindAllStringSubmatch(string(wf[strings.Index(string(wf), "\njobs:\n"):]), -1)
	if len(jobs) != 8 {
		t.Errorf("%d jobs, want the guard, verdict, engine, build, rebuild, install, os and publish", len(jobs))
	}
	for _, j := range jobs {
		if !regexp.MustCompile(`(?m)^    timeout-minutes: \d+$`).MatchString(j[2]) {
			t.Errorf("the job %s has no time limit", j[1])
		}
	}
}

// A licence off the list stops the release, naming the module (#3457): the licences member, with a list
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

// The licences are read on every target GoReleaser builds (#3684's review): a module can be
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
// (#3532: bytefmt's NOTICE, go-udiff's LICENSE-MIT beside its LICENSE-BSD).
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

// A change to the program skein ships carries a change file (#3457): what this branch changes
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

// pageBeforeBuild is what in release.yml's build job, text, leaves the page to be built
// inside GoReleaser's run, or not at all, each as a line of its own; nil when none.
func pageBeforeBuild(text string) []string {
	job := ciJobs(text)["build"]
	if len(job) == 0 {
		return []string{"release.yml has no build job"}
	}
	page, build := slices.Index(job, "        run: go tool -modfile=tools/task.mod task release-page"), slices.Index(job, "      - name: Build")
	var out []string
	switch {
	case page < 0:
		out = append(out, "no step of build builds the page (task release-page)")
	case build < 0:
		return []string{"build has no Build step"}
	case page > build:
		out = append(out, "build builds the page after its Build step")
	}
	if !strings.Contains(strings.Join(job, "\n"), "SKEIN_PAGE_BUILT: '1'") {
		out = append(out, "Build does not set SKEIN_PAGE_BUILT, so goreleaser's before hook would build the page again")
	}
	return out
}

// B-719: every archive carries the view's page. The release builds it in a step of its own
// before Build, which sets SKEIN_PAGE_BUILT, under which release-page, goreleaser's before
// hook, takes the page already built and refuses, building nothing, where there is none. The
// drives take the page's step out, and SKEIN_PAGE_BUILT out of Build.
//
// What it costs when this fails: an archive's skein view answers that it was built without its
// page, or GoReleaser's run rebuilds it unseen.
func TestTheReleaseBuildsThePageBeforeGoReleaser(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, p := range pageBeforeBuild(text) {
		t.Error(p)
	}
	tf, err := os.ReadFile(filepath.Join("..", "..", "..", "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?s)\n  release-page:\n.*?\{\{if \.SKEIN_PAGE_BUILT\}\}echo "release-page: [^"]*" >&2; exit 1\{\{else\}\}[^\n]*\n[^\n]*ci --prefix site`).Match(tf) {
		t.Error("release-page does not refuse, building nothing, when SKEIN_PAGE_BUILT is set: a missing page would be built inside GoReleaser's run")
	}
	step := "      - name: Build the page\n        run: go tool -modfile=tools/task.mod task release-page\n\n"
	if !strings.Contains(text, step) {
		t.Fatalf("no step reads %q, which the drive moves", step)
	}
	if len(pageBeforeBuild(strings.Replace(text, step, "", 1))) == 0 {
		t.Error("the drive, no page step: nothing named, so the test cannot tell")
	}
	if len(pageBeforeBuild(strings.Replace(text, "          SKEIN_PAGE_BUILT: '1'\n", "", 1))) == 0 {
		t.Error("the drive, Build without SKEIN_PAGE_BUILT: nothing named, so the test cannot tell")
	}
}
