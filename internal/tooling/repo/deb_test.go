package repo

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// releasePackageTask is the text of the Taskfile's release-package task, up to the next task.
func releasePackageTask(taskfile string) string {
	_, rest, ok := strings.Cut(taskfile, "\n  release-package:\n")
	if !ok {
		return ""
	}
	if end := regexp.MustCompile(`(?m)^  [\w-]+:\n`).FindStringIndex(rest); end != nil {
		rest = rest[:end[0]]
	}
	return rest
}

// debContentsFaults is what a package built from nfpm, nfpm.yaml, by task, the Taskfile's
// release-package, would get wrong: not a deb and an rpm, not for both Linux arches, a file other
// than /usr/bin/skein, /usr/bin/skein-hook, /usr/bin/skein-engine and the licence, or anything
// under /etc or /lib/systemd.
func debContentsFaults(nfpm, task string) []string {
	var out []string
	if task == "" {
		return []string{"the Taskfile has no release-package, so no deb or rpm is built"}
	}
	if !strings.Contains(task, "for p in deb rpm; do") {
		out = append(out, "release-package does not make both a deb and an rpm")
	}
	if !strings.Contains(task, "- for: [amd64, arm64]") {
		out = append(out, "release-package does not package both Linux arches")
	}
	for _, want := range []string{"arch: ${ARCH}", "platform: linux"} {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(want) + `$`).MatchString(nfpm) {
			out = append(out, "nfpm.yaml lacks "+want)
		}
	}
	srcs := map[string]string{"/usr/bin/skein": "skein", "/usr/bin/skein-hook": "skein", "/usr/bin/skein-engine": "skein-engine", "/usr/share/doc/skein/LICENSE": "../../../../LICENSE"}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^  - src: (\S+)\n    dst: (\S+)$`).FindAllStringSubmatch(nfpm, -1) {
		src, d := m[1], m[2]
		want, known := srcs[d]
		switch {
		case strings.HasPrefix(d, "/etc") || strings.HasPrefix(d, "/lib/systemd") || strings.HasPrefix(d, "/usr/lib/systemd"):
			out = append(out, "nfpm.yaml puts "+d+" in the package: no unit or config, skein setup writes the user's (R6)")
		case !known:
			out = append(out, "nfpm.yaml puts "+d+" in the package, which holds only skein, skein-hook, skein-engine and the licence")
		case src != want:
			out = append(out, "nfpm.yaml puts "+src+" at "+d+", want "+want)
		default:
			seen[d] = true
		}
	}
	for _, d := range slices.Sorted(maps.Keys(srcs)) {
		if !seen[d] {
			out = append(out, "nfpm.yaml does not put "+d+" in the package")
		}
	}
	return out
}

// #2746: the release's Linux packages hold skein, skein-hook, skein-engine and the licence, for
// amd64 and arm64 in both formats, and no unit file or anything under /etc (R6). This holds
// nfpm.yaml and release-package as data; that each package is made from both programs is gate
// package's refusal of a target without them, before nfpm runs. The plants: a systemd unit added
// to the contents, the rpm taken out, a config file under /etc, the licence taken out, and
// skein-engine taken out.
//
// What it costs when this fails: a package installs a unit or a config as root, or leaves out the
// hook binary, skein-engine or the licence a download must carry.
func TestDebContents(t *testing.T) {
	t.Parallel()
	nfpm, task := readRepoFile(t, "nfpm.yaml"), releasePackageTask(readRepoFile(t, "Taskfile.yml"))
	for _, f := range debContentsFaults(nfpm, task) {
		t.Error(f)
	}
	plant := func(name string, inTask bool, from, to, want string) {
		t.Helper()
		n, k := nfpm, task
		if inTask {
			k = strings.Replace(task, from, to, 1)
		} else {
			n = strings.Replace(nfpm, from, to, 1)
		}
		if n == nfpm && k == task {
			t.Fatalf("%s: the plant took nothing out: nfpm.yaml or release-package is not written as this test expects", name)
		}
		if f := debContentsFaults(n, k); !slices.ContainsFunc(f, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("%s passed: %v", name, f)
		}
	}
	licence := "  - src: ../../../../LICENSE\n    dst: /usr/share/doc/skein/LICENSE\n"
	plant("a systemd unit", false, licence, licence+"  - src: skein.service\n    dst: /lib/systemd/system/skein.service\n", "/lib/systemd")
	plant("a config under /etc", false, licence, licence+"  - src: skein.toml\n    dst: /etc/skein/skein.toml\n", "/etc/skein")
	plant("no rpm", true, "for p in deb rpm; do", "for p in deb; do", "a deb and an rpm")
	plant("no licence", false, licence, "", "LICENSE")
	plant("no skein-engine", false, "  - src: skein-engine\n    dst: /usr/bin/skein-engine\n", "", "/usr/bin/skein-engine")
}
