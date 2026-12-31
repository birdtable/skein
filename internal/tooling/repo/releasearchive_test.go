package repo

import (
	"maps"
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

// archiveContentsFaults is what a release built from cfg would leave out of an archive: the
// skein binary of ./cmd/skein for darwin and linux on amd64 and arm64, skein-engine and
// skein-database as the release's engine jobs built them for the archive's own target, and README.md and CHANGELOG.md
// beside them. LICENSE and NOTICE are TestSkeinIsApacheAndEveryArchiveCarriesTheLicenceAndTheNotice's.
func archiveContentsFaults(cfg string) []string {
	var out []string
	var skein *releaseBuild
	builds := releaseBuilds(cfg)
	for i := range builds {
		if builds[i].main == "./cmd/skein" {
			skein = &builds[i]
		}
	}
	targets := map[string]bool{"darwin/amd64": true, "darwin/arm64": true, "linux/amd64": true, "linux/arm64": true}
	switch {
	case skein == nil:
		out = append(out, ".goreleaser.yaml builds no ./cmd/skein, so no archive carries skein")
	case skein.binary != "skein":
		out = append(out, ".goreleaser.yaml names ./cmd/skein's binary "+skein.binary+", not skein")
	default:
		built := map[string]bool{}
		for _, o := range skein.goos {
			for _, a := range skein.goarch {
				built[o+"/"+a] = true
			}
		}
		for _, tgt := range slices.Sorted(maps.Keys(targets)) {
			if !built[tgt] {
				out = append(out, "skein is not built for "+tgt+", so that archive does not carry it")
			}
		}
	}
	files := archiveFiles([]byte(cfg))
	if len(files) == 0 {
		return append(out, ".goreleaser.yaml's archive lists no files")
	}
	for _, want := range []string{"README.md", "CHANGELOG.md"} {
		if !slices.Contains(files, want) {
			out = append(out, ".goreleaser.yaml's archive does not carry "+want)
		}
	}
	for _, program := range []string{"skein-engine", "skein-database"} {
		if !slices.Contains(files, ".tools/engine/{{ .Os }}_{{ .Arch }}/"+program+"*") {
			out = append(out, ".goreleaser.yaml's archive does not carry "+program+", from .tools/engine/<os>_<arch>, where task release-engine builds it")
		}
	}
	return out
}

// Every release archive carries skein, built from ./cmd/skein for each of the four
// targets, skein-engine and skein-database for the archive's own target, and README.md and CHANGELOG.md beside them;
// the licence and the notice are held by TestSkeinIsApacheAndEveryArchiveCarriesTheLicenceAndTheNotice.
// The hook is skein's own hook command, so it is no binary of its own. The plants: the skein build
// entry taken out, a target taken out, the changelog taken out of the archive, and each of those two.
//
// What it costs when this fails: a release ships an archive with no skein in it, or none for
// one of the systems it says it serves, or without the notes that say what changed.
func TestArchiveContents(t *testing.T) {
	t.Parallel()
	cfg := readRepoFile(t, ".goreleaser.yaml")
	for _, f := range archiveContentsFaults(cfg) {
		t.Error(f)
	}

	noBuild := regexp.MustCompile(`(?m)^  - main: \./cmd/skein\n(?:    .*\n)*`).ReplaceAllString(cfg, "")
	if noBuild == cfg {
		t.Fatal("the plant took nothing out: the skein build entry is not written as this test expects")
	}
	if f := archiveContentsFaults(noBuild); !slices.ContainsFunc(f, func(s string) bool { return strings.Contains(s, "builds no ./cmd/skein") }) {
		t.Errorf("a release with no skein build passed: %v", f)
	}
	noArm := strings.Replace(cfg, "goarch: [amd64, arm64]", "goarch: [amd64]", 1)
	if noArm == cfg {
		t.Fatal("the plant took nothing out: goarch is not written as this test expects")
	}
	if f := archiveContentsFaults(noArm); len(f) != 2 || !strings.Contains(f[0], "darwin/arm64") || !strings.Contains(f[1], "linux/arm64") {
		t.Errorf("a release with no arm64 build: %v", f)
	}
	noChangelog := regexp.MustCompile(`(?m)^[ \t]+- \{src: CHANGELOG\.md[^\n]*\n`).ReplaceAllString(cfg, "")
	if noChangelog == cfg {
		t.Fatal("the plant took nothing out: the archive's files are not written as this test expects")
	}
	if f := archiveContentsFaults(noChangelog); len(f) != 1 || !strings.Contains(f[0], "CHANGELOG.md") {
		t.Errorf("an archive without CHANGELOG.md: %v", f)
	}
	for _, program := range []string{"skein-engine", "skein-database"} {
		without := regexp.MustCompile(`(?m)^[ \t]+- \{src: '\.tools/engine/[^\n]*/`+program+`\*'[^\n]*\n`).ReplaceAllString(cfg, "")
		if without == cfg {
			t.Fatalf("the plant took nothing out: the archive's %s is not written as this test expects", program)
		}
		if f := archiveContentsFaults(without); len(f) != 1 || !strings.Contains(f[0], "carry "+program+",") {
			t.Errorf("an archive without %s: %v", program, f)
		}
	}
}
