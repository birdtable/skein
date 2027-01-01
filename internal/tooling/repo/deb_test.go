package repo

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// nfpmsStanza is the text of .goreleaser.yaml's nfpms: section, up to the next top-level key.
func nfpmsStanza(cfg string) string {
	var out []string
	in := false
	for line := range strings.Lines(cfg) {
		if line != "" && line[0] != ' ' && line[0] != '#' && line[0] != '\n' {
			in = strings.HasPrefix(line, "nfpms:")
			continue
		}
		if in {
			out = append(out, line)
		}
	}
	return strings.Join(out, "")
}

// desktopTree is the line of nfpms that packs the desktop entries and icons: the folder inside the
// tree task release-desktop writes, and where the package puts it.
var desktopTree = regexp.MustCompile(`      - \{src: \.tools/desktop(\S+), dst: (\S+), type: tree\}\n`)

// debContentsFaults is what a package built from cfg would get wrong: not a deb and an rpm, not
// for both Linux arches (the build's goarch, which nfpm packages once each), skein-hook in the rpm
// (rpm can't put a program where the packages up to v0.8.1 had a folder) or not in the deb, a file other than
// /usr/bin/skein, /usr/bin/skein-engine, the deb's /usr/bin/skein-hook, /usr/bin/skein-database, the
// licence and the tree of desktop entries task release-desktop writes, put where that tree has them, or anything under /etc or /lib/systemd.
func debContentsFaults(cfg string) []string {
	st := nfpmsStanza(cfg)
	if st == "" {
		return []string{".goreleaser.yaml has no nfpms, so no deb or rpm is built"}
	}
	var out []string
	// nfpm puts each Linux build a stanza names in bindir
	for _, format := range []struct{ name, builds string }{{"deb", "skein, skein-engine, skein-hook"}, {"rpm", "skein, skein-engine"}} {
		if !regexp.MustCompile(`(?m)^    ids: \[` + format.builds + `\]\n(    package_name: .*\n)?    formats: \[` + format.name + `\]$`).MatchString(st) {
			out = append(out, "nfpms has no "+format.name+" of "+format.builds+" alone")
		}
	}
	for _, program := range []string{"skein", "skein-engine", "skein-hook"} {
		if !slices.ContainsFunc(releaseBuilds(cfg), func(b releaseBuild) bool {
			return b.main == "./cmd/"+program && slices.Contains(b.goos, "linux") && slices.Contains(b.goarch, "amd64") && slices.Contains(b.goarch, "arm64")
		}) {
			out = append(out, "there is no "+program+" build for linux on amd64 and arm64, so no package holds "+program)
		}
	}
	installs := []string{"/usr/bin/skein-database", "/usr/share/doc/skein/LICENSE"}
	desktop := desktopTree.FindStringSubmatch(st)
	if desktop == nil || desktop[1] != desktop[2] {
		out = append(out, "nfpms does not put the desktop entries where task release-desktop has them")
	}
	dsts := map[string]bool{}
	for _, m := range regexp.MustCompile(`dst:\s*([^,}\s]+)`).FindAllStringSubmatch(st, -1) {
		d := m[1]
		switch {
		case strings.HasPrefix(d, "/etc") || strings.HasPrefix(d, "/lib/systemd") || strings.HasPrefix(d, "/usr/lib/systemd"):
			out = append(out, "nfpms puts "+d+" in the package: no unit or config, skein fleet init writes the user's (R6)")
		case desktop != nil && d == desktop[2]:
		case slices.Contains(installs, d):
			dsts[d] = true
		default:
			out = append(out, "nfpms puts "+d+" in the package, which holds only skein, skein-hook, skein-engine, skein-database, the licence and the desktop entries")
		}
	}
	for _, want := range installs {
		if !dsts[want] {
			out = append(out, "nfpms does not put "+want+" in the package")
		}
	}
	if strings.Contains(st, "scripts:") {
		out = append(out, "nfpms gives a package a script, which its manager runs as root")
	}
	if !regexp.MustCompile(`(?m)^    bindir:\s*/usr/bin\s*$`).MatchString(st) {
		out = append(out, "nfpms bindir is not /usr/bin, so skein is not /usr/bin/skein")
	}
	return out
}

// The release's Linux packages hold skein, skein-engine, skein-database and the licence, and the
// .deb skein-hook, for amd64 and arm64 in both formats, and no script, unit file or anything under /etc (R6). This holds the
// config as data; that the built packages carry each program is what task release-carries holds in
// the release and its dry run. The plants: a systemd unit added to the contents, the rpm taken out,
// a config file under /etc, and the licence, the skein-engine and skein-hook builds and skein-database each
// taken out, skein-hook packed a second time, taken out of the .deb and put in the .rpm, and a script.
//
// What it costs when this fails: a package installs a unit or a config as root, or leaves out the
// hook binary or the licence a download must carry.
func TestDebContents(t *testing.T) {
	t.Parallel()
	cfg := readRepoFile(t, ".goreleaser.yaml")
	for _, f := range debContentsFaults(cfg) {
		t.Error(f)
	}
	plant := func(name, from, to, want string) {
		t.Helper()
		bad := strings.Replace(cfg, from, to, 1)
		if bad == cfg {
			t.Fatalf("%s: the plant took nothing out: nfpms is not written as this test expects", name)
		}
		if f := debContentsFaults(bad); !slices.ContainsFunc(f, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("%s passed: %v", name, f)
		}
	}
	unit := "      - {src: LICENSE, dst: /usr/share/doc/skein/LICENSE}\n"
	plant("a systemd unit", unit, unit+"      - {src: skein.service, dst: /lib/systemd/system/skein.service}\n", "/lib/systemd")
	plant("a config under /etc", unit, unit+"      - {src: skein.toml, dst: /etc/skein/skein.toml}\n", "/etc/skein")
	plant("no rpm", "    formats: [rpm]\n", "    formats: [apk]\n", "no rpm of")
	plant("a deb without skein-hook", "ids: [skein, skein-engine, skein-hook]", "ids: [skein, skein-engine]", "no deb of")
	plant("an rpm with skein-hook", "ids: [skein, skein-engine]\n", "ids: [skein, skein-engine, skein-hook]\n", "no rpm of")
	plant("no licence", unit, "", "LICENSE")
	desktop := desktopTree.FindStringSubmatch(cfg)
	if desktop == nil {
		t.Fatal("nfpms packs no desktop entries as this test expects")
	}
	plant("no desktop entries", desktop[0], "", "the desktop entries where")
	plant("the desktop entries elsewhere", desktop[0], strings.Replace(desktop[0], "dst: ", "dst: /elsewhere", 1), "the desktop entries where")
	plant("no skein-engine", "  - main: ./cmd/skein-engine\n", "  - main: ./cmd/skein-plain\n", "no package holds skein-engine")
	plant("no skein-hook", "  - main: ./cmd/skein-hook\n", "  - main: ./cmd/skein-plain\n", "no package holds skein-hook")
	plant("a script", "      buildhost: localhost\n", "      buildhost: localhost\n      scripts:\n        pretrans: packaging/clear\n", "as root")
	database := "      - {src: '.tools/engine/linux_{{ .Arch }}/skein-database', dst: /usr/bin/skein-database, file_info: {mode: 0755}}\n"
	plant("no skein-database", database, "", "/usr/bin/skein-database")
	plant("skein-hook packed a second time", database, database+strings.ReplaceAll(database, "skein-database", "skein-hook"), "skein-hook in the package")
}
