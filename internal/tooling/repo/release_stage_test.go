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

// The release is birdtable/ci's go-release.yml, called at main, and nothing else: no
// job of release.yml has steps of its own, and the call alone is granted contents: write, which
// go-release.yml gives its publish job alone (birdtable/ci docs/go-release.md), and the two its signing job takes. The call runs no test again but
// on the systems a drain's proof leaves out, builds only a tree a drain proved, twice to the same
// bytes, and installs it on Linux and macOS; its own fixture tests hold its jobs to that. What this
// repo holds is what it gives the call: the drain's proof (test.yml, from a drain or the merge
// queue alone), the four skein-databases, the install runners and the smoke's PASS by name, and os on
// macOS. .goreleaser.yaml builds with no path of the runner and the commit's time, in
// the binary and in every file of the archive, so two builds can be the same.
//
// What it costs when this fails: a tag whose tree nothing proved is built and handed on, what is
// handed on is not what the tag builds, an archive that does not run on a Mac goes out, or a job
// of this repository's own takes a token that writes.
func TestTheReleaseBuildsOnlyAProvedTreeTwiceAndInstalls(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/release.yml")
	jobs := ciJobs(wf)
	if len(jobs) != 1 || jobs["release"] == nil {
		t.Fatalf("release.yml's jobs are %d, want release, the call, alone", len(jobs))
	}
	if strings.Contains(wf, "\n    steps:") || strings.Contains(wf, "\n    runs-on:") {
		t.Error("release.yml has a job of its own, with steps or a runner: every job is a call")
	}
	if got := ciKey(jobs["release"], "uses"); got != "birdtable/ci/.github/workflows/go-release.yml@main" {
		t.Errorf("release.yml's release job uses %q, want birdtable/ci's go-release.yml at main", got)
	}
	if !strings.Contains(wf, "\npermissions:\n  contents: read\n  actions: read\n\n") {
		t.Error("release.yml's token does not read contents and actions alone")
	}
	writes := 0
	for l := range strings.SplitSeq(wf, "\n") {
		if code := strings.TrimSpace(l); !strings.HasPrefix(code, "#") && strings.Contains(code, ": write") {
			writes++
		}
	}
	if writes != 3 || !strings.Contains(strings.Join(jobs["release"], "\n"), "    permissions:\n      contents: write\n      id-token: write\n      attestations: write\n      actions: read\n") {
		t.Error("release.yml grants a write besides the call's three: contents, which its publish job takes, and id-token and attestations, its signing job's")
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
	} {
		if got := callInput(wf, key); got != want {
			t.Errorf("release.yml's call has %s: %q, want %q", key, got, want)
		}
	}
	// Linux's skein-databases link in an image named here by digest, never go-release's default, whose arm64
	// libc.a can't reach the whole of the program's table; the nightly's dry run links in the same one
	image := callInput(wf, "engine-image")
	if !regexp.MustCompile(`^buildpack-deps:noble@sha256:[0-9a-f]{64}$`).MatchString(image) {
		t.Errorf("release.yml's engine-image is %q, want Ubuntu 24.04's by its digest: linux_arm64 does not link in go-release's default", image)
	}
	if night := readRepoFile(t, ".github/workflows/long-runs.yml"); !strings.Contains(night, "\n      engine-image: "+image+"\n") {
		t.Errorf("long-runs.yml's dry run does not link in %s, release.yml's image: a night would prove another link", image)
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
	// go test on macOS takes 23 minutes, twice what the rest of a release does: the nightly runs it
	if strings.Contains(wf, "\n      os:") || strings.Contains(wf, "\n      os-command:") {
		t.Error("release.yml runs go test on a system of its own: that is long-runs.yml's, every night")
	}
	g := readRepoFile(t, ".goreleaser.yaml")
	for _, want := range []string{"      - -trimpath\n", "    mod_timestamp: '{{ .CommitTimestamp }}'\n", "    builds_info:\n      mtime: '{{ .CommitDate }}'\n", "    rpm:\n      buildhost: localhost\n"} {
		if !strings.Contains(g, want) {
			t.Errorf(".goreleaser.yaml lacks %q: two builds of a tag would differ", strings.TrimSpace(want))
		}
	}
	files := archiveFiles([]byte(g))
	if n := len(regexp.MustCompile(`(?m)^[ \t]+- \{src: .*\binfo: \{[^}]*\bmtime: '\{\{ \.CommitDate \}\}'`).FindAllString(g, -1)); len(files) == 0 || n != len(files) {
		t.Errorf("%d of the archive's %d files take the commit's time: two builds of a tag would differ", n, len(files))
	}
	// skein-database is built outside GoReleaser, on each system's runner, twice: with no path of the
	// runner in it, no symbols, and only the commit's own stamp, so the two passes are the same bytes
	tf := readRepoFile(t, "Taskfile.yml")
	if want := `go build -trimpath -ldflags "-s -w`; !strings.Contains(tf[strings.Index(tf, "\n  release-engine:\n"):], want) {
		t.Errorf("the Taskfile's release-engine lacks %q: skein-database's two builds would differ", want)
	}
}

// The Taskfile's release-engine builds skein-database, the one program built with
// cgo, engine-table measures its table of addresses, and neither builds nor
// measures skein-engine, which links no C code. The smoke's snapshot has
// release-engine build this system's own first: it starts the Engine, which
// needs it.
//
// What it costs when this fails: a release's build stops at a program its
// engine jobs never made, or the program outgrows what its libraries reach and
// the release is the first to say so.
func TestTheReleaseBuildsAndMeasuresTheCgoProgram(t *testing.T) {
	t.Parallel()
	for task, want := range map[string]string{
		"release-engine": "/skein-database ./cmd/skein-database\n",
		"engine-table":   "engine-table .tools/engine/{{.TARGET}}/skein-database ",
		"smoke-install":  "{task: release-engine, vars: {TARGET: '{{OS}}_{{ARCH}}'}}",
	} {
		block := ciTaskBlock(t, task)
		if !strings.Contains(block, want) {
			t.Errorf("the Taskfile's %s lacks %q: skein-database is not built, or not measured", task, want)
		}
		if strings.Contains(block, "skein-engine") {
			t.Errorf("the Taskfile's %s names skein-engine, which GoReleaser builds without cgo", task)
		}
	}
}
