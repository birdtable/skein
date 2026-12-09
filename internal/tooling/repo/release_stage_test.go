package repo

import (
	"regexp"
	"strings"
	"testing"
)

// callInput is the value of the release job's with: key, a block scalar's lines joined with
// their indent taken off, or a one-line value as written; "" when the key is not there.
func callInput(wf, key string) string {
	lines := ciJobs(wf)["release"]
	for i, l := range lines {
		v, ok := strings.CutPrefix(l, "      "+key+":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if v != "|" && v != ">-" {
			return v
		}
		var out []string
		for _, l := range lines[i+1:] {
			if l != "" && !strings.HasPrefix(l, "        ") {
				break
			}
			out = append(out, strings.TrimPrefix(l, "        "))
		}
		sep := "\n"
		if v == ">-" {
			sep = " "
		}
		return strings.TrimSpace(strings.Join(out, sep))
	}
	return ""
}

// The release is birdtable/ci's go-release.yml, called at a full commit sha, and publish, the one
// job whose token writes (#3574, birdtable/ci docs/go-release.md). The call runs no test again but
// on the systems a drain's proof leaves out, builds only a tree a drain proved, twice to the same
// bytes, and installs it on Linux and macOS; its own fixture tests hold its jobs to that. What this
// repo holds is what it gives the call: the drain's proof (test.yml, from a drain or the merge
// queue alone), the four engines, the install runners and the smoke's PASS by name, os on macOS,
// and a publish that builds nothing and checks the call's artifact against the commit it proved
// before it publishes. .goreleaser.yaml builds with no path of the runner and the commit's time, in
// the binary and in every file of the archive, so two builds can be the same.
//
// What it costs when this fails: a tag whose tree nothing proved is published, what is published
// is not what the tag builds, or an archive that does not run on a Mac goes out.
func TestTheReleasePublishesOnlyAProvedTreeBuiltTwiceAndInstalled(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/release.yml")
	jobs := ciJobs(wf)
	if len(jobs) != 2 || jobs["release"] == nil || jobs["publish"] == nil {
		t.Fatalf("release.yml's jobs are %d, want release, the call, and publish", len(jobs))
	}
	if got := ciKey(jobs["release"], "uses"); !regexp.MustCompile(`^birdtable/ci/\.github/workflows/go-release\.yml@[0-9a-f]{40} # `).MatchString(got) {
		t.Errorf("release.yml's release job uses %q, want birdtable/ci's go-release.yml at a full commit sha", got)
	}
	if got := ciKey(jobs["publish"], "needs"); got != "release" {
		t.Errorf("release.yml's publish needs %q, want release: it publishes only when the whole call is green", got)
	}
	if !strings.Contains(wf, "\npermissions:\n  contents: read\n  actions: read\n\n") {
		t.Error("release.yml's token does not read contents alone: only publish writes")
	}
	if strings.Count(wf, "contents: write") != 1 || !strings.Contains(strings.Join(jobs["publish"], "\n"), "      contents: write") {
		t.Error("a job besides publish can write contents")
	}
	if strings.Contains(strings.Join(jobs["release"], "\n"), "secrets") {
		t.Error("release.yml hands the call a secret: it builds with a token that only reads")
	}
	// the call asks for proved-tree-<tree> from a green run of this repo's test.yml, from a drain
	// or the merge queue alone
	for key, want := range map[string]string{
		"tag":            "${{ inputs.tag }}",
		"workflow-paths": `'[".github/workflows/test.yml"]'`,
		"proof-sources":  "batch,merge_group",
		"batch-branch":   "drain-*",
		"engine-command": `go tool -modfile=tools/task.mod task release-engine TARGET="$TARGET"`,
		"os":             `'["macos-latest"]'`,
	} {
		if got := callInput(wf, key); got != want {
			t.Errorf("release.yml's call has %s: %q, want %q", key, got, want)
		}
	}
	for _, target := range []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64"} {
		if !strings.Contains(callInput(wf, "engine-targets"), `"target": "`+target+`"`) {
			t.Errorf("release.yml's call builds no engine for %s", target)
		}
	}
	for _, bad := range []string{"continue-on-error", "on-main: false", "guard-command"} {
		if strings.Contains(wf, bad) {
			t.Errorf("release.yml holds %q: a tree no drain proved would pass", bad)
		}
	}
	install := callInput(wf, "install") + "\n" + callInput(wf, "install-command")
	for _, want := range []string{`{"os": "ubuntu-latest", "archive": "linux_amd64"}`, `{"os": "macos-latest", "archive": "darwin_arm64"}`, "^--- PASS: TestTheReleaseArchiveRunsInAFreshHome "} {
		if !strings.Contains(install, want) {
			t.Errorf("release.yml's install lacks %q", want)
		}
	}
	if osCmd := callInput(wf, "os-command"); !strings.Contains(osCmd, "go test -count=1 -timeout 45m ./...") {
		t.Errorf("release.yml's os-command lacks go test: the systems a drain's proof leaves out are tested at the tag:\n%s", osCmd)
	}
	publish := strings.Join(jobs["publish"], "\n")
	proved, sums, pub := strings.Index(publish, `[ "$now" = "$SHA" ]`), strings.Index(publish, "sha256sum -c checksums.txt"), strings.Index(publish, "gh release create")
	if proved < 0 || sums < 0 || pub < 0 || proved > pub || sums > pub {
		t.Error("release.yml's publish does not hold the tag to the commit the call proved, and the assets to checksums.txt, before it publishes")
	}
	for _, bad := range []string{"goreleaser", "setup-go", "actions/checkout", "go tool", "go test"} {
		if strings.Contains(publish, bad) {
			t.Errorf("release.yml's publish holds %q: the job that writes builds and runs nothing", bad)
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
}
