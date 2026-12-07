package repo

import (
	"regexp"
	"strings"
	"testing"
)

// The release runs no test again and publishes only a tree a drain proved, built twice to the
// same bytes and installed on Linux and macOS (#3574).
// verdict asks for the tree's proved-tree artifact from a green drain run of this repo's test.yml
// before anything is built; build builds both programs for each target on that target's own
// runner, twice, on the same runner label, with no token minted; compare holds each program to
// its second build, byte for byte; package makes each pass's archives and packages, the rebuild
// pass handing its checksums.txt on; install runs each system's own archive into a fresh home and
// asks for the smoke's PASS by name; publish, the one job whose token writes, builds nothing and
// publishes only when the two checksums.txt are the same. .goreleaser.yaml builds with no path of
// the runner and the commit's time, and the packaging gives every file the commit's time, so two
// builds can be the same.
//
// What it costs when this fails: a tag whose tree nothing proved is published, what is published
// is not what the tag builds, or an archive that does not run on a Mac goes out.
func TestTheReleasePublishesOnlyAProvedTreeBuiltTwiceAndInstalled(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/release.yml")
	jobs := ciJobs(wf)
	for _, bad := range []string{"go test -count=1 -timeout 10m ./...", `IDS="race`, "TESTALL"} {
		if strings.Contains(wf, bad) {
			t.Errorf("release.yml tests again (%q): the tag's tree was proved by its drain", bad)
		}
	}
	for job, want := range map[string]string{
		"verdict": "guard", "build": "[guard, verdict]", "package": "[guard, build]", "compare": "[guard, build]",
		"install": "[guard, package]", "publish": "[guard, package, compare, install]",
	} {
		if got := ciKey(jobs[job], "needs"); got != want {
			t.Errorf("release.yml's %s needs %q, want %q", job, got, want)
		}
	}
	for job, lines := range jobs {
		block := strings.Join(lines, "\n")
		if job != "publish" && !strings.Contains(block, "      contents: read") {
			t.Errorf("release.yml's %s does not read contents alone: only publish writes", job)
		}
		if job != "publish" && strings.Contains(block, "secrets.") {
			t.Errorf("release.yml's %s holds a secret: only publish writes", job)
		}
	}
	verdict := strings.Join(jobs["verdict"], "\n")
	for _, want := range []string{"actions: read", "name=proved-tree-$tree", `.path == ".github/workflows/test.yml"`, `.head_repository.full_name == $repo`, `.conclusion == "success"`, `startswith("drain-")`, "exit 1"} {
		if !strings.Contains(verdict, want) {
			t.Errorf("release.yml's verdict lacks %q", want)
		}
	}
	// each target's two builds on one runner label, so the C toolchain is the same for both
	build := strings.Join(jobs["build"], "\n")
	for _, want := range []string{"pass: [build, rebuild]", "{target: linux_amd64, os: ubuntu-24.04}", "{target: linux_arm64, os: ubuntu-24.04-arm}",
		"{target: darwin_amd64, os: macos-15-intel}", "{target: darwin_arm64, os: macos-15}", "SKEIN_PAGE_BUILT: '1'", "task release-build", "name: bin-${{ matrix.pass }}-${{ matrix.target }}"} {
		if !strings.Contains(build, want) {
			t.Errorf("release.yml's build lacks %q", want)
		}
	}
	compare := strings.Join(jobs["compare"], "\n")
	for _, want := range []string{"for t in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do", "for p in skein skein-engine; do", `cmp "bins/bin-build-$t/$t/$p" "bins/bin-rebuild-$t/$t/$p"`, `exit "$bad"`} {
		if !strings.Contains(compare, want) {
			t.Errorf("release.yml's compare lacks %q: a program built twice may differ unseen", want)
		}
	}
	pkg := strings.Join(jobs["package"], "\n")
	for _, want := range []string{"pattern: bin-${{ matrix.pass }}-*", "task run IDS=licences", "task release-package", "name: release-dist", "name: release-rebuild"} {
		if !strings.Contains(pkg, want) {
			t.Errorf("release.yml's package lacks %q", want)
		}
	}
	install := strings.Join(jobs["install"], "\n")
	for _, want := range []string{"- os: ubuntu-latest\n            archive: linux_amd64", "- os: macos-latest\n            archive: darwin_arm64", "^--- PASS: TestTheReleaseArchiveRunsInAFreshHome "} {
		if !strings.Contains(install, want) {
			t.Errorf("release.yml's install lacks %q", want)
		}
	}
	publish := strings.Join(jobs["publish"], "\n")
	same, pub := strings.Index(publish, "cmp dist/checksums.txt rebuild/checksums.txt"), strings.Index(publish, "gh release create")
	if same < 0 || pub < 0 || same > pub {
		t.Error("release.yml's publish does not compare the two builds' checksums.txt before it publishes")
	}
	for _, bad := range []string{"goreleaser", "setup-go"} {
		if strings.Contains(publish, bad) {
			t.Errorf("release.yml's publish holds %q: the job that writes builds nothing", bad)
		}
	}
	g := readRepoFile(t, ".goreleaser.yaml")
	for want, n := range map[string]int{"      - -trimpath\n": 2, "    mod_timestamp: '{{ .CommitTimestamp }}'\n": 2} {
		if got := strings.Count(g, want); got != n {
			t.Errorf(".goreleaser.yaml has %q %d times, want once in each of its %d builds: two builds of a tag would differ", strings.TrimSpace(want), got, n)
		}
	}
	for _, key := range []string{"archives", "nfpms", "release", "checksum"} {
		if regexp.MustCompile(`(?m)^` + key + `:`).MatchString(g) {
			t.Errorf(".goreleaser.yaml has %s: GoReleaser builds the programs alone, and the packaging job makes the rest", key)
		}
	}
	// the packaging gives every file of the archives and packages the commit's time
	task := releasePackageTask(readRepoFile(t, "Taskfile.yml"))
	for _, want := range []string{"AT: {sh: git log -1 --format=%ct}", "package .tools/release/bin dist {{.VERSION}} {{.AT}}", "SOURCE_DATE_EPOCH={{.AT}}"} {
		if !strings.Contains(task, want) {
			t.Errorf("release-package lacks %q: two packagings of a tag would differ", want)
		}
	}
}
