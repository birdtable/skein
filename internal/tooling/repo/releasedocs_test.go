package repo

// The release docs say what is in the tree, and nothing that is not: the
// tasks and scripts they name exist, and no make target, since the Makefile is gone (#3457), they name no signing step, the
// assets the install section downloads are the ones the release builds, and
// no page says skein runs on Windows before a release builds for it (#3465).

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// releaseTexts reads each page that says how a release is made and
// installed; AGENTS.md is read from its Releases section to the next, since
// the rest of it names gates, not the release.
func releaseTexts(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range []string{"docs/releasing.md", "README.md", "AGENTS.md"} {
		s := readRepoFile(t, f)
		if f == "AGENTS.md" {
			s = section(s, "## Releases")
		}
		out[f] = s
	}
	return out
}

func readRepoFile(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root(t), f))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// section is s from the heading to the next heading of its level, or the end.
func section(s, heading string) string {
	i := strings.Index(s, "\n"+heading+"\n")
	if i < 0 {
		return ""
	}
	s = s[i+1:]
	level := heading[:strings.IndexByte(heading, ' ')+1]
	if j := strings.Index(s[len(heading):], "\n"+level); j >= 0 {
		return s[:len(heading)+j]
	}
	return s
}

var (
	codeSpan     = regexp.MustCompile("`([^`\n]+)`")
	runTarget    = regexp.MustCompile(`(?:^|\s)(make|task) ([a-z][a-z0-9-]*)`)
	scriptPath   = regexp.MustCompile(`(?:\.github/)?\bscripts/[a-z0-9][a-z0-9.-]*`)
	taskfileTask = regexp.MustCompile(`(?m)^  ([a-z][a-z0-9-]*):$`)
)

// missingNames is every task and script doc names, in its code spans and code
// blocks, that targets and exists do not know, and every make target it names.
func missingNames(doc string, targets map[string]bool, exists func(string) bool) []string {
	var code []string
	for _, m := range codeSpan.FindAllStringSubmatch(doc, -1) {
		code = append(code, m[1])
	}
	for _, b := range regexp.MustCompile("(?s)```[a-z]*\n(.*?)```").FindAllStringSubmatch(doc, -1) {
		code = append(code, strings.Split(b[1], "\n")...)
	}
	var out []string
	for _, c := range code {
		for _, m := range runTarget.FindAllStringSubmatch(c, -1) {
			if m[1] == "make" || !targets[m[2]] {
				out = append(out, m[1]+" "+m[2])
			}
		}
	}
	for _, p := range scriptPath.FindAllString(doc, -1) {
		if !exists(p) {
			out = append(out, p)
		}
	}
	return out
}

// taskNames is every task the Taskfile defines, by its name under tasks.
func taskNames(taskfile string) map[string]bool {
	out := map[string]bool{}
	if _, tasks, ok := strings.Cut(taskfile, "\ntasks:\n"); ok {
		for _, m := range taskfileTask.FindAllStringSubmatch(tasks, -1) {
			out[m[1]] = true
		}
	}
	return out
}

// What it costs when this fails: whoever cuts a release runs a task or a
// script the page names, and it is not there.
func TestTheReleaseDocsNameOnlyTargetsAndScriptsThatExist(t *testing.T) {
	t.Parallel()
	r := root(t)
	targets := taskNames(readRepoFile(t, "Taskfile.yml"))
	for _, want := range []string{"release", "release-mac", "proof-go", "check", "verify"} {
		if !targets[want] {
			t.Fatalf("the Taskfile's tasks, as read here, lack %s: %v", want, targets)
		}
	}
	exists := func(p string) bool { _, err := os.Stat(filepath.Join(r, p)); return err == nil }
	for f, s := range releaseTexts(t) {
		if s == "" {
			t.Errorf("%s: no release text read", f)
		}
		for _, n := range missingNames(s, targets, exists) {
			t.Errorf("%s names %s, which the tree does not have", f, n)
		}
	}
	planted := "Run `task release-sign VERSION=v1.2.3`, then `scripts/release-sign`, or `make release`."
	if got := missingNames(planted, targets, exists); len(got) != 3 {
		t.Errorf("a task, a script and a make target that do not exist were let through: %v", got)
	}
}

// signing is a signing step, a signature or the tool that makes one: skein's
// releases carry none, and the proof of a download is checksums.txt.
var signing = regexp.MustCompile(`(?i)\bcosign\b|\bsigstore\b|\bsignatures?\b|\bsigning step\b|\bdraft[- ,]+(then[- ]+)?sign`)

// What it costs when this fails: a user looks for a signature that no
// release has, or a release runner waits on a signing step that does not
// exist (skein#2758, skein#2759).
func TestTheReleaseDocsNameNoSigningStep(t *testing.T) {
	t.Parallel()
	for f, s := range releaseTexts(t) {
		for i, line := range strings.Split(s, "\n") {
			if m := signing.FindString(line); m != "" {
				t.Errorf("%s:%d: %q, and a release is not signed", f, i+1, m)
			}
		}
	}
	for _, line := range []string{"verify it with cosign", "the release's signature", "draft, then sign", "the signing step"} {
		if !signing.MatchString(line) {
			t.Errorf("%q was let through", line)
		}
	}
	for _, line := range []string{"The binaries are not signed or notarised", "the page's design", "signs nobody in"} {
		if signing.MatchString(line) {
			t.Errorf("%q was refused", line)
		}
	}
}

var (
	goosList   = regexp.MustCompile(`(?m)^\s*goos:\s*\[([^\]]*)\]`)
	goarchList = regexp.MustCompile(`(?m)^\s*goarch:\s*\[([^\]]*)\]`)
	checksum   = regexp.MustCompile(`(?m)^\s*name_template:\s*(\S+)`)
	osArch     = regexp.MustCompile(`(?:^|[^A-Za-z0-9])((?:darwin|linux|windows|freebsd)_[a-z0-9]+)`)
)

func list(s string) []string {
	var out []string
	for x := range strings.SplitSeq(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// releaseAssets is what .goreleaser.yaml builds: each goos_goarch an archive
// is named for, and the checksum file's name.
func releaseAssets(t *testing.T, cfg string) (map[string]bool, string) {
	t.Helper()
	oses, arches, sum := goosList.FindStringSubmatch(cfg), goarchList.FindStringSubmatch(cfg), checksum.FindStringSubmatch(cfg)
	if oses == nil || arches == nil || sum == nil {
		t.Fatalf(".goreleaser.yaml: goos, goarch or the checksum name_template is not read")
	}
	out := map[string]bool{}
	for _, o := range list(oses[1]) {
		for _, a := range list(arches[1]) {
			out[o+"_"+a] = true
		}
	}
	return out, sum[1]
}

// assetFaults is every system doc names that the release does not build,
// every one it builds that doc leaves out, and whether doc names the
// checksum file.
func assetFaults(doc string, built map[string]bool, sum string) []string {
	var out []string
	named := map[string]bool{}
	for _, m := range osArch.FindAllStringSubmatch(doc, -1) {
		a := m[1]
		named[a] = true
		if !built[a] {
			out = append(out, a+" is named, and the release builds no such archive")
		}
	}
	for a := range built {
		if !named[a] {
			out = append(out, a+" is built, and not named")
		}
	}
	if !strings.Contains(doc, sum) {
		out = append(out, sum+" is not named")
	}
	sort.Strings(out)
	return out
}

// What it costs when this fails: a user copies the install section and
// downloads an archive no release has, or checks it against a file of
// another name.
func TestTheInstallSectionDownloadsWhatTheReleaseBuilds(t *testing.T) {
	t.Parallel()
	built, sum := releaseAssets(t, readRepoFile(t, ".goreleaser.yaml"))
	install := section(readRepoFile(t, "README.md"), "## Installation")
	holds := section(readRepoFile(t, "docs/releasing.md"), "## What a release holds")
	for _, c := range []struct{ name, doc string }{{"README.md Installation", install}, {"docs/releasing.md What a release holds", holds}} {
		if c.doc == "" {
			t.Errorf("%s: not read", c.name)
		}
		for _, f := range assetFaults(c.doc, built, sum) {
			t.Errorf("%s: %s", c.name, f)
		}
	}
	broken := strings.Replace(install, "linux_arm64", "linux_aarch64", 1)
	if got := assetFaults(broken, built, sum); len(got) != 2 {
		t.Errorf("an asset renamed in the install section only: %v", got)
	}
}

// windowsClaim is a page saying skein runs on Windows.
var windowsClaim = regexp.MustCompile(`(?i)\bruns on windows\b|\bwindows is supported\b|\bsupports windows\b|windows_(?:amd64|arm64)\b`)

// What it costs when this fails: a user on Windows reads that skein runs
// there and downloads a release that has nothing for them.
func TestNoPageSaysWindowsBeforeAReleaseBuildsIt(t *testing.T) {
	t.Parallel()
	cfg := readRepoFile(t, ".goreleaser.yaml") + readRepoFile(t, ".github/workflows/release.yml")
	if strings.Contains(strings.ToLower(cfg), "windows") {
		return // the release builds for Windows: the pages may say so
	}
	pages := releaseTexts(t)
	pages["CONTRIBUTING.md"] = readRepoFile(t, "CONTRIBUTING.md")
	for f, s := range pages {
		for i, line := range strings.Split(s, "\n") {
			if m := windowsClaim.FindString(line); m != "" {
				t.Errorf("%s:%d: %q, and no release builds for Windows", f, i+1, m)
			}
		}
	}
	for _, line := range []string{"skein runs on Windows", "skein_1.0.0_windows_amd64.tar.gz"} {
		if !windowsClaim.MatchString(line) {
			t.Errorf("%q was let through", line)
		}
	}
	if windowsClaim.MatchString("macOS and Linux. Windows is not supported.") {
		t.Error("Windows is not supported was refused")
	}
}
