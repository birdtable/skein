package repo

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// releaseBuild is one entry of .goreleaser.yaml's builds, the fields this test reads.
type releaseBuild struct {
	main, binary string
	goos, goarch []string
}

// releaseBuilds is .goreleaser.yaml's build entries: each starts "  - " under builds:, and its
// scalar and flow-list fields are the lines indented under it, as the file writes them.
func releaseBuilds(cfg string) []releaseBuild {
	var out []releaseBuild
	field := regexp.MustCompile(`^(  - |    )([a-z]+):\s*(.*)$`)
	in := false
	for line := range strings.Lines(cfg) {
		line = strings.TrimRight(line, "\n")
		if line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "#") {
			in = line == "builds:"
			continue
		}
		m := field.FindStringSubmatch(line)
		if !in || m == nil {
			continue
		}
		if m[1] == "  - " {
			out = append(out, releaseBuild{})
		}
		if len(out) == 0 {
			continue
		}
		b, v := &out[len(out)-1], strings.TrimSpace(m[3])
		switch m[2] {
		case "main":
			b.main = v
		case "binary":
			b.binary = v
		case "goos":
			b.goos = list(strings.Trim(v, "[]"))
		case "goarch":
			b.goarch = list(strings.Trim(v, "[]"))
		}
	}
	return out
}

// archiveContentsFaults is what a release built from cfg, .goreleaser.yaml, and packaged by pkg, the
// gate helper's package.go, would leave out of an archive: skein from ./cmd/skein and skein-engine
// from ./cmd/skein-engine, each built for darwin and linux on amd64 and arm64 into
// <os>_<arch>/<name>, where gate package takes it, and the archive carrying both with README.md and
// CHANGELOG.md beside them. LICENSE and NOTICE are TestSkeinIsApacheAndEveryArchiveCarriesTheLicenceAndTheNotice's.
func archiveContentsFaults(cfg, pkg string) []string {
	var out []string
	builds := releaseBuilds(cfg)
	targets := []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"}
	for _, prog := range []string{"skein", "skein-engine"} {
		i := slices.IndexFunc(builds, func(b releaseBuild) bool { return b.main == "./cmd/"+prog })
		if i < 0 {
			out = append(out, ".goreleaser.yaml builds no ./cmd/"+prog+", so no archive carries "+prog)
			continue
		}
		if want := "'{{ .Os }}_{{ .Arch }}/" + prog + "'"; builds[i].binary != want {
			out = append(out, ".goreleaser.yaml names ./cmd/"+prog+"'s binary "+builds[i].binary+", not "+want+", where gate package takes it")
		}
		built := map[string]bool{}
		for _, o := range builds[i].goos {
			for _, a := range builds[i].goarch {
				built[o+"/"+a] = true
			}
		}
		for _, tgt := range targets {
			if !built[tgt] {
				out = append(out, prog+" is not built for "+tgt+", so that archive does not carry it")
			}
		}
	}
	files := archiveFiles([]byte(pkg))
	if len(files) == 0 {
		return append(out, packageSource+" lists no files for the archives")
	}
	for _, want := range []string{"README.md", "CHANGELOG.md", "skein", "skein-engine"} {
		if !slices.Contains(files, want) {
			out = append(out, "the release's archives (gate package) do not carry "+want)
		}
	}
	return out
}

// #2744: every release archive carries skein and skein-engine, each built from its command for
// each of the four targets, and README.md and CHANGELOG.md beside them; the licence and the notice
// are held by TestSkeinIsApacheAndEveryArchiveCarriesTheLicenceAndTheNotice. The hook is skein's
// own hook command, so it is no binary of its own. The plants: the skein build entry taken out, a
// target taken out, the changelog taken out of the archive, and skein-engine.
//
// What it costs when this fails: a release ships an archive with no skein or skein-engine in it,
// or none for one of the systems it says it serves, or without the notes that say what changed.
func TestArchiveContents(t *testing.T) {
	t.Parallel()
	cfg, pkg := readRepoFile(t, ".goreleaser.yaml"), readRepoFile(t, packageSource)
	for _, f := range archiveContentsFaults(cfg, pkg) {
		t.Error(f)
	}

	noBuild := regexp.MustCompile(`(?m)^  - id: skein\n(?:    .*\n)*`).ReplaceAllString(cfg, "")
	if noBuild == cfg {
		t.Fatal("the plant took nothing out: the skein build entry is not written as this test expects")
	}
	if f := archiveContentsFaults(noBuild, pkg); !slices.ContainsFunc(f, func(s string) bool { return strings.Contains(s, "builds no ./cmd/skein,") }) {
		t.Errorf("a release with no skein build passed: %v", f)
	}
	noArm := strings.Replace(cfg, "goarch: [amd64, arm64]", "goarch: [amd64]", 1)
	if noArm == cfg {
		t.Fatal("the plant took nothing out: goarch is not written as this test expects")
	}
	if f := archiveContentsFaults(noArm, pkg); len(f) != 2 || !strings.Contains(f[0], "darwin/arm64") || !strings.Contains(f[1], "linux/arm64") {
		t.Errorf("a release with no arm64 build: %v", f)
	}
	for name, written := range map[string]string{"CHANGELOG.md": `"CHANGELOG.md"`, "skein-engine": "kernelspec.EngineProgram"} {
		without := strings.Replace(pkg, written+", ", "", 1)
		if without == pkg {
			without = strings.Replace(pkg, ", "+written, "", 1)
		}
		if without == pkg {
			t.Fatalf("the plant took nothing out: %s is not written in %s as this test expects", name, packageSource)
		}
		if f := archiveContentsFaults(cfg, without); len(f) != 1 || !strings.Contains(f[0], name) {
			t.Errorf("an archive without %s: %v", name, f)
		}
	}
}
