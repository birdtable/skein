package repo

import (
	"regexp"
	"strings"
	"testing"
)

// The release runs no test again and publishes only a tree a drain proved, built twice to the
// same bytes and installed on Linux and macOS (#3574).
// verdict asks for the tree's proved-tree artifact from a green drain run of this repo's test.yml
// before anything is built; engine builds skein-engine on each system's runner twice, one pass for
// build and one for rebuild; build and rebuild each build the tag, rebuild with no token minted;
// install runs each system's own archive into a fresh home and asks for the smoke's PASS by name;
// publish, the one job whose token writes, builds nothing and publishes only when the two
// checksums.txt are the same. .goreleaser.yaml builds with no path of the runner and the commit's
// time, in the binary and in every file of the archive, so two builds can be the same.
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
		"verdict": "guard", "engine": "[guard, verdict]", "build": "[guard, verdict, engine]", "rebuild": "[guard, verdict, engine]",
		"install": "[guard, build]", "os": "[guard, verdict]", "publish": "[guard, build, rebuild, install, os]",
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
	}
	verdict := strings.Join(jobs["verdict"], "\n")
	// birdtable/ci's tree-proof asks for proved-tree-<tree> from a green run of this repo's test.yml,
	// of its own code, from a drain or the merge queue alone, at the tag's commit, which
	// validate-sha holds to main; and nothing lets a refusal pass.
	for _, want := range []string{
		"actions: read",
		`sha=$(gh api "repos/$REPO/commits/refs/tags/$TAG" --jq .sha)`,
		"uses: birdtable/ci/actions/validate-sha@",
		"uses: birdtable/ci/actions/tree-proof@",
		"sha: ${{ steps.tag.outputs.sha }}",
		"tag-sha: ${{ steps.tag.outputs.sha }}",
		`workflow-paths: '[".github/workflows/test.yml"]'`,
		"batch-branch: drain-*",
	} {
		if !strings.Contains(verdict, want) {
			t.Errorf("release.yml's verdict lacks %q", want)
		}
	}
	if !regexp.MustCompile(`(?m)^\s+proof-sources: batch,merge_group$`).MatchString(verdict) {
		t.Error("release.yml's verdict does not take its proof from a drain or the merge queue alone: want proof-sources: batch,merge_group")
	}
	for _, bad := range []string{"continue-on-error", "on-main: false"} {
		if strings.Contains(verdict, bad) {
			t.Errorf("release.yml's verdict holds %q: a tree no drain proved would pass", bad)
		}
	}
	rebuild := strings.Join(jobs["rebuild"], "\n")
	if strings.Contains(rebuild, "secrets.") {
		t.Error("release.yml's rebuild holds a secret: it builds with a token that only reads")
	}
	if !strings.Contains(rebuild, "SKEIN_PAGE_BUILT: '1'") || !strings.Contains(rebuild, "name: release-rebuild") {
		t.Error("release.yml's rebuild does not build with the page it built, or does not hand its checksums.txt on")
	}
	install := strings.Join(jobs["install"], "\n")
	for _, want := range []string{"- os: ubuntu-latest\n            archive: linux_amd64", "- os: macos-latest\n            archive: darwin_arm64", "^--- PASS: TestTheReleaseArchiveRunsInAFreshHome "} {
		if !strings.Contains(install, want) {
			t.Errorf("release.yml's install lacks %q", want)
		}
	}
	osJob := strings.Join(jobs["os"], "\n")
	for _, want := range []string{"os: [macos-latest]", "fail-fast: false", "ref: refs/tags/${{ env.TAG }}", "go test -count=1 -timeout 45m ./..."} {
		if !strings.Contains(osJob, want) {
			t.Errorf("release.yml's os lacks %q: the systems a drain's proof leaves out are tested at the tag", want)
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
	for _, want := range []string{"      - -trimpath\n", "    mod_timestamp: '{{ .CommitTimestamp }}'\n", "    builds_info:\n      mtime: '{{ .CommitDate }}'\n"} {
		if !strings.Contains(g, want) {
			t.Errorf(".goreleaser.yaml lacks %q: two builds of a tag would differ", strings.TrimSpace(want))
		}
	}
	files := archiveFiles([]byte(g))
	if n := len(regexp.MustCompile(`(?m)^[ \t]+- \{src: .*\binfo: \{[^}]*\bmtime: '\{\{ \.CommitDate \}\}'`).FindAllString(g, -1)); len(files) == 0 || n != len(files) {
		t.Errorf("%d of the archive's %d files take the commit's time: two builds of a tag would differ", n, len(files))
	}
	// skein-engine is built outside GoReleaser, on each system's runner, twice: with no path of the
	// runner in it, no symbols, and only the commit's own stamp, so the two passes are the same bytes
	tf := readRepoFile(t, "Taskfile.yml")
	if want := `go build -trimpath -ldflags "-s -w`; !strings.Contains(tf[strings.Index(tf, "\n  release-engine:\n"):], want) {
		t.Errorf("the Taskfile's release-engine lacks %q: the engine's two builds would differ", want)
	}
	for _, pass := range []string{"pattern: engine-build-*", "pattern: engine-rebuild-*"} {
		if !strings.Contains(wf, pass) {
			t.Errorf("release.yml does not join %s: build and rebuild would carry the same pass's engines", pass)
		}
	}
}
