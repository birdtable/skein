package repo

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/programs"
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
// skein and skein-engine binaries of ./cmd/skein and ./cmd/skein-engine for darwin and linux on amd64 and arm64,
// skein-database as the release's engine jobs built it for the archive's own target, and README.md and CHANGELOG.md
// beside them. LICENSE and NOTICE are TestSkeinIsApacheAndEveryArchiveCarriesTheLicenceAndTheNotice's.
func archiveContentsFaults(cfg string) []string {
	out := append(buildFaults(cfg, "skein"), buildFaults(cfg, "skein-engine")...)
	files := archiveFiles([]byte(cfg))
	if len(files) == 0 {
		return append(out, ".goreleaser.yaml's archive lists no files")
	}
	for _, want := range []string{"README.md", "CHANGELOG.md"} {
		if !slices.Contains(files, want) {
			out = append(out, ".goreleaser.yaml's archive does not carry "+want)
		}
	}
	if !slices.Contains(files, ".tools/engine/{{ .Os }}_{{ .Arch }}/skein-database*") {
		out = append(out, ".goreleaser.yaml's archive does not carry skein-database, from .tools/engine/<os>_<arch>, where task release-engine builds it")
	}
	for _, want := range macFiles {
		if !slices.Contains(files, want) {
			out = append(out, ".goreleaser.yaml's archive for a Mac does not carry "+want)
		}
	}
	return out
}

// macFiles is what .goreleaser.yaml has a Mac's archive alone take: the
// rest of Skein.app and the links beside it.
var macFiles = []string{
	".tools/engine/{{ .Os }}_{{ .Arch }}/Skein Database*",
	"packaging/{{ .Os }}/skein-app/Skein.app/Contents/*.plist",
	"packaging/{{ .Os }}/skein-app/Skein.app/Contents/Resources/*",
	"packaging/{{ .Os }}/links/*",
}

// buildFaults is what cfg's build of ./cmd/<program> would leave out of an archive: the program
// itself, its name, its version's stamp, or one of the four targets; and that it is built with cgo,
// which one runner can't do for every target.
func buildFaults(cfg, program string) []string {
	builds := releaseBuilds(cfg)
	i := slices.IndexFunc(builds, func(b releaseBuild) bool { return b.main == "./cmd/"+program })
	if i < 0 {
		return []string{".goreleaser.yaml builds no ./cmd/" + program + ", so no archive carries " + program}
	}
	b := builds[i]
	var out []string
	want := `'{{ if eq .Os "darwin" }}skein-app/Skein.app/Contents/MacOS/` + programs.Part(program).Shown() + "{{ else }}" + program + "{{ end }}'"
	if b.binary != want {
		out = append(out, ".goreleaser.yaml names ./cmd/"+program+"'s binary "+b.binary+", not "+want)
	}
	_, entry, _ := strings.Cut(cfg, "\n  - main: ./cmd/"+program+"\n")
	entry, _, _ = strings.Cut(entry, "\n  - ")
	for _, want := range []string{"- CGO_ENABLED=0\n", "- -s -w -X main.version={{ .Tag }} -X main.commit={{ .ShortCommit }}\n", "- -trimpath\n", "mod_timestamp: '{{ .CommitTimestamp }}'\n"} {
		if !strings.Contains(entry, want) {
			out = append(out, ".goreleaser.yaml's build of "+program+" lacks "+strings.TrimSpace(want))
		}
	}
	for _, goos := range []string{"darwin", "linux"} {
		for _, arch := range []string{"amd64", "arm64"} {
			if !slices.Contains(b.goos, goos) || !slices.Contains(b.goarch, arch) {
				out = append(out, program+" is not built for "+goos+"/"+arch+", so that archive does not carry it")
			}
		}
	}
	return out
}

// Every release archive carries skein and skein-engine, built without cgo for each of the four
// targets, skein-database for the archive's own target, and README.md and CHANGELOG.md beside them;
// the licence and the notice are held by TestSkeinIsApacheAndEveryArchiveCarriesTheLicenceAndTheNotice.
// The hook is skein's own hook command, so it is no binary of its own. The plants: each build
// entry taken out, a target taken out, an Engine built with cgo, and the changelog and
// skein-database each taken out of the archive.
//
// What it costs when this fails: a release ships an archive with no skein in it, or none for
// one of the systems it says it serves, or without the notes that say what changed.
func TestArchiveContents(t *testing.T) {
	t.Parallel()
	cfg := readRepoFile(t, ".goreleaser.yaml")
	for _, f := range archiveContentsFaults(cfg) {
		t.Error(f)
	}

	for _, program := range []string{"skein", "skein-engine"} {
		noBuild := regexp.MustCompile(`(?m)^  - main: \./cmd/`+program+`\n(?:    .*\n)*`).ReplaceAllString(cfg, "")
		if noBuild == cfg {
			t.Fatalf("the plant took nothing out: the %s build entry is not written as this test expects", program)
		}
		if f := archiveContentsFaults(noBuild); len(f) != 1 || !strings.Contains(f[0], "builds no ./cmd/"+program+",") {
			t.Errorf("a release with no %s build: %v", program, f)
		}
	}
	for _, file := range macFiles {
		without := regexp.MustCompile(`(?m)^[ \t]+- \{src: '`+regexp.QuoteMeta(file)+`'[^\n]*\n`).ReplaceAllString(cfg, "")
		if f := archiveContentsFaults(without); len(f) != 1 || !strings.Contains(f[0], "does not carry "+file) {
			t.Errorf("a Mac's archive without %s: %v", file, f)
		}
	}
	before, after, _ := strings.CutLast(cfg, "CGO_ENABLED=0")
	if f := archiveContentsFaults(before + "CGO_ENABLED=1" + after); len(f) != 1 || !strings.Contains(f[0], "build of skein-engine lacks - CGO_ENABLED=0") {
		t.Errorf("a release whose Engine is built with cgo: %v", f)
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
	without := regexp.MustCompile(`(?m)^[ \t]+- \{src: '\.tools/engine/[^\n]*/skein-database\*'[^\n]*\n`).ReplaceAllString(cfg, "")
	if without == cfg {
		t.Fatal("the plant took nothing out: the archive's skein-database is not written as this test expects")
	}
	if f := archiveContentsFaults(without); len(f) != 1 || !strings.Contains(f[0], "carry skein-database,") {
		t.Errorf("an archive without skein-database: %v", f)
	}
}
