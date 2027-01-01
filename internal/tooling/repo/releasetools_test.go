package repo

import (
	"bufio"
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// releasePlatforms are the systems the fleet runs, each of which a release tool is pinned for.
func releasePlatforms() []string {
	return []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"}
}

// A releasePin is one platform's entry of a tools.yaml row.
type releasePin struct{ url, archive, member, sha256 string }

// A releaseTool is one from: release row of tools.yaml.
type releaseTool struct {
	id, version, released string
	pins                  map[string]releasePin
}

// releaseTools reads tools.yaml's from: release rows, line by line as the file is written: a row
// opens at "  - id:", its platforms at six spaces, and their keys at eight.
func releaseTools(t *testing.T, b []byte) []releaseTool {
	t.Helper()
	var all []releaseTool
	var cur *releaseTool
	var plat string
	var from string
	flush := func() {
		if cur != nil && from == "release" {
			all = append(all, *cur)
		}
	}
	key := regexp.MustCompile(`^( *)(?:- )?([a-z0-9/_]+):\s*(.*)$`)
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		m := key.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		indent, k, v := len(m[1]), m[2], strings.Trim(m[3], `"`)
		switch {
		case indent == 2 && k == "id":
			flush()
			cur, plat, from = &releaseTool{id: v, pins: map[string]releasePin{}}, "", ""
		case cur == nil:
		case indent == 4 && k == "version":
			cur.version = v
		case indent == 4 && k == "released":
			cur.released = v
		case indent == 4 && k == "from":
			from = v
		case indent == 6:
			plat = k
		case indent == 8 && plat != "":
			p := cur.pins[plat]
			switch k {
			case "url":
				p.url = v
			case "archive":
				p.archive = v
			case "member":
				p.member = v
			case "sha256":
				p.sha256 = v
			}
			cur.pins[plat] = p
		}
	}
	flush()
	return all
}

// releaseTag is the tag the publisher releases tool's version under: v and the version, but for
// rcodesign, whose repository holds several programs and names the program in each one's tag.
func releaseTag(tool releaseTool) string {
	if tool.id == "rcodesign" {
		return "apple-codesign/" + tool.version
	}
	return "v" + tool.version
}

// published is the sha256 each archive has in a publisher's checksum file, by the archive's
// name: "<sha256>  <name>" lines, as goreleaser and syft write them.
func published(b []byte) map[string]string {
	sums := map[string]string{}
	for line := range strings.SplitSeq(string(b), "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			sums[f[1]] = f[0]
		}
	}
	return sums
}

// Each release tool tools.yaml pins, which hatch tools fetch places in .tools/bin and runs
// from there, never from PATH, is pinned for every platform the fleet runs: a url on the
// publisher's own release of the row's version, the archive's sha256, the program's name in it
// and the program's sha256. Each archive's sha256 is the one the publisher's checksum file of
// that release gives (testdata/release-checksums/<id>_<version>_checksums.txt, its lines
// verbatim), and the row says the day it was released. syft, which the release's SBOM needs, is
// one of them. A release's age is not judged: any release may be pinned on the day it is
// published.
//
// What it costs when this fails: a release runs a tool nobody pinned, an archive's sha256 is a
// typo that hatch then refuses on the release day.
func TestReleaseToolPins(t *testing.T) {
	t.Parallel()
	root := root(t)
	b, err := os.ReadFile(filepath.Join(root, "tools.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	tools := releaseTools(t, b)
	ids := make([]string, 0, len(tools))
	hex := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, tool := range tools {
		ids = append(ids, tool.id)
		sums, err := os.ReadFile(filepath.Join(root, "internal", "tooling", "repo", "testdata", "release-checksums", tool.id+"_"+tool.version+"_checksums.txt"))
		if err != nil {
			t.Errorf("%s %s: no publisher's checksum file to check its archives against: %v", tool.id, tool.version, err)
			continue
		}
		pub := published(sums)
		if _, err := time.Parse(time.DateOnly, tool.released); err != nil {
			t.Errorf("%s: released %q is no date", tool.id, tool.released)
		}
		for _, plat := range releasePlatforms() {
			p, ok := tool.pins[plat]
			if !ok {
				t.Errorf("%s: no pin for %s", tool.id, plat)
				continue
			}
			if !strings.HasPrefix(p.url, "https://github.com/") || !strings.Contains(p.url, "/releases/download/"+releaseTag(tool)+"/") {
				t.Errorf("%s %s: url %s is not on the publisher's %s release", tool.id, plat, p.url, releaseTag(tool))
			}
			if !hex.MatchString(p.archive) || !hex.MatchString(p.sha256) || p.member == "" {
				t.Errorf("%s %s: archive, member and sha256 must each be set, the sha256s 64 lowercase hex", tool.id, plat)
			}
			if want, ok := pub[path.Base(p.url)]; !ok || p.archive != want {
				t.Errorf("%s %s: archive sha256 %s, and the publisher's checksum file gives %q for %s", tool.id, plat, p.archive, want, path.Base(p.url))
			}
		}
	}
	for _, want := range []string{"goreleaser", "syft", "resvg", "rcodesign"} {
		if !slices.Contains(ids, want) {
			t.Errorf("tools.yaml pins no release of %s: it holds %v", want, ids)
		}
	}
}
