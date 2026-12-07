package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// elfProgram is the smallest ELF program debug/elf reads: one program header of kind typ.
func elfProgram(t *testing.T, typ elf.ProgType) []byte {
	t.Helper()
	var b bytes.Buffer
	h := elf.Header64{Type: uint16(elf.ET_EXEC), Machine: uint16(elf.EM_X86_64), Version: uint32(elf.EV_CURRENT),
		Phoff: 64, Ehsize: 64, Phentsize: 56, Phnum: 1, Shentsize: 64}
	copy(h.Ident[:], elf.ELFMAG)
	h.Ident[elf.EI_CLASS], h.Ident[elf.EI_DATA], h.Ident[elf.EI_VERSION] = byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)
	for _, v := range []any{h, elf.Prog64{Type: uint32(typ), Filesz: 120, Memsz: 120}} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

// releaseInputs is a tree with the docs and a bin folder with both programs for each target, the
// Linux engines static; change replaces or (nil) removes a file, by its path under the folder.
func releaseInputs(t *testing.T, change map[string][]byte) (root, bin string) {
	t.Helper()
	root = isolate.TempDir(t)
	bin = filepath.Join(root, "bin")
	files := map[string][]byte{}
	for _, d := range releaseDocs() {
		files[d] = []byte("the " + d + "\n")
	}
	for _, target := range releaseTargets() {
		files["bin/"+target+"/skein"] = []byte("skein for " + target)
		files["bin/"+target+"/skein-engine"] = []byte("engine for " + target)
		if strings.HasPrefix(target, "linux_") {
			files["bin/"+target+"/skein-engine"] = elfProgram(t, elf.PT_LOAD)
		}
	}
	maps.Copy(files, change)
	for p, b := range files {
		if b == nil {
			continue
		}
		write(t, root, p, string(b))
	}
	return root, bin
}

// archiveEntries is each entry of the .tar.gz at path: its header, as read back.
func archiveEntries(t *testing.T, path string) []*tar.Header {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if !z.ModTime.IsZero() || z.Name != "" {
		t.Errorf("%s's gzip header holds a name %q or a time %s", path, z.Name, z.ModTime)
	}
	var hs []*tar.Header
	r := tar.NewReader(z)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return hs
		}
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, h)
	}
}

// The release's own packaging: gate package writes the four archives from what the four runners
// built, each with both programs and the five docs at the top, in name order, owned by 0, at the
// commit's time, and the same bytes from the same inputs; gate checksums names the eight assets.
// The plants: a target with no skein-engine, a Linux skein-engine that names an interpreter, a doc
// missing, a time that is not a number, and a folder short of a package.
//
// What it costs when this fails: an archive goes out without skein-engine, with a Linux engine
// that needs a glibc the machine may not have, or with bytes a rebuild does not make again.
func TestTheReleaseIsPackagedTheSameFromTheSameBuilds(t *testing.T) {
	t.Parallel()
	root, bin := releaseInputs(t, nil)
	var said bytes.Buffer
	pack := func(out string) {
		t.Helper()
		if code := packageRelease(releasePackaging{root: root, bin: bin, out: out, version: "1.2.3", at: "1765000000"}, &lines{w: &said}, &lines{w: &said}); code != 0 {
			t.Fatalf("package: exit %d\n%s", code, said.String())
		}
	}
	one, two := isolate.TempDir(t), isolate.TempDir(t)
	pack(one)
	pack(two)
	want := "CHANGELOG.md LICENSE NOTICE README.md THIRD_PARTY_NOTICES skein skein-engine"
	for _, target := range releaseTargets() {
		name := "skein_1.2.3_" + target + ".tar.gz"
		a, _ := os.ReadFile(filepath.Join(one, name))
		b, _ := os.ReadFile(filepath.Join(two, name))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Errorf("%s: two packagings of the same builds are not the same bytes (%d and %d)", name, len(a), len(b))
		}
		var got []string
		for _, h := range archiveEntries(t, filepath.Join(one, name)) {
			got = append(got, h.Name)
			if h.Uid != 0 || h.Gid != 0 || !h.ModTime.Equal(time.Unix(1765000000, 0)) {
				t.Errorf("%s: %s is owned by %d:%d at %s", name, h.Name, h.Uid, h.Gid, h.ModTime)
			}
			if mode := h.Mode; (h.Name == "skein" || h.Name == "skein-engine") != (mode == 0o755) {
				t.Errorf("%s: %s has mode %o", name, h.Name, mode)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s holds %v, want %s", name, got, want)
		}
	}
	for _, p := range []string{"skein_1.2.3_linux_amd64.deb", "skein_1.2.3_linux_arm64.deb", "skein_1.2.3_linux_amd64.rpm", "skein_1.2.3_linux_arm64.rpm"} {
		write(t, one, p, "a package")
	}
	if code := releaseChecksums(one, &lines{w: &said}, &lines{w: &said}); code != 0 {
		t.Fatalf("checksums: exit %d\n%s", code, said.String())
	}
	sums := textOf(t, filepath.Join(one, "checksums.txt"))
	if n := strings.Count(sums, "\n"); n != 8 || !strings.Contains(sums, "  skein_1.2.3_darwin_amd64.tar.gz\n") {
		t.Errorf("checksums.txt has %d lines:\n%s", n, sums)
	}

	for _, plant := range []struct {
		name    string
		change  map[string][]byte
		at      string
		targets []string
		want    string
	}{
		{"no skein-engine", map[string][]byte{"bin/darwin_arm64/skein-engine": nil}, "1765000000", nil, "darwin_arm64: no skein-engine built for it"},
		{"a dynamic Linux engine", map[string][]byte{"bin/linux_arm64/skein-engine": elfProgram(t, elf.PT_INTERP)}, "1765000000", nil, "linux_arm64: its skein-engine is not statically linked: it names an interpreter"},
		{"a doc missing", map[string][]byte{"NOTICE": nil}, "1765000000", nil, "NOTICE is missing"},
		{"a target not the release's", nil, "1765000000", []string{"windows_amd64"}, "windows_amd64 is not a release target"},
		{"a time not a number", nil, "yesterday", nil, "the commit's Unix time"},
	} {
		r, b := releaseInputs(t, plant.change)
		var e bytes.Buffer
		if code := packageRelease(releasePackaging{root: r, bin: b, out: isolate.TempDir(t), version: "1.2.3", at: plant.at, targets: plant.targets}, &lines{w: &e}, &lines{w: &e}); code == 0 || !strings.Contains(e.String(), plant.want) {
			t.Errorf("%s: exit %d, want a refusal naming %q:\n%s", plant.name, code, plant.want, e.String())
		}
	}
	short := isolate.TempDir(t)
	pack(short)
	var e bytes.Buffer
	if code := releaseChecksums(short, &lines{w: &e}, &lines{w: &e}); code != 1 || !strings.Contains(e.String(), "want 8") {
		t.Errorf("a folder of archives with no packages: exit %d\n%s", code, e.String())
	}
}
