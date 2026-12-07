package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// elfProgram is the smallest ELF program header table debug/elf reads: one
// program header of kind typ, and no sections.
func elfProgram(t *testing.T, typ elf.ProgType) []byte {
	t.Helper()
	var b bytes.Buffer
	h := elf.Header64{Type: uint16(elf.ET_EXEC), Machine: uint16(elf.EM_X86_64), Version: uint32(elf.EV_CURRENT),
		Phoff: 64, Ehsize: 64, Phentsize: 56, Phnum: 1, Shentsize: 64}
	copy(h.Ident[:], elf.ELFMAG)
	h.Ident[elf.EI_CLASS], h.Ident[elf.EI_DATA], h.Ident[elf.EI_VERSION] = byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)
	p := elf.Prog64{Type: uint32(typ), Off: 0, Filesz: 120, Memsz: 120}
	for _, v := range []any{h, p} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

// tarBytes is a gzipped tar of files, each name with its bytes.
func tarBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for name, body := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// deb is a .deb, an ar archive, installing paths.
func deb(t *testing.T, paths ...string) []byte {
	t.Helper()
	files := map[string][]byte{}
	for _, p := range paths {
		files["."+p] = []byte("x")
	}
	data := tarBytes(t, files)
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	for _, m := range []struct {
		name string
		body []byte
	}{{"debian-binary", []byte("2.0\n")}, {"control.tar.gz", tarBytes(t, nil)}, {"data.tar.gz", data}} {
		fmt.Fprintf(&b, "%-16s%-12s%-6s%-6s%-8s%-10d`\n", m.name, "0", "0", "0", "100644", len(m.body))
		b.Write(m.body)
		if len(m.body)%2 == 1 {
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}

// rpmHeaderBytes is an rpm header holding paths, split into its directory
// names, base names and the index joining them; nil paths makes an empty one.
func rpmHeaderBytes(paths []string) []byte {
	var dirs, bases []string
	var index []int32
	at := map[string]int32{}
	for _, p := range paths {
		d := filepath.Dir(p) + "/"
		if _, ok := at[d]; !ok {
			at[d] = int32(len(dirs))
			dirs = append(dirs, d)
		}
		bases, index = append(bases, filepath.Base(p)), append(index, at[d])
	}
	var store, entries bytes.Buffer
	entry := func(tag, typ uint32, count int) {
		for _, v := range []uint32{tag, typ, uint32(store.Len()), uint32(count)} {
			_ = binary.Write(&entries, binary.BigEndian, v)
		}
	}
	n := 0
	if len(paths) > 0 {
		entry(1116, 4, len(index))
		for _, i := range index {
			_ = binary.Write(&store, binary.BigEndian, i)
		}
		for _, tagged := range []struct {
			tag  uint32
			list []string
		}{{1117, bases}, {1118, dirs}} {
			entry(tagged.tag, 8, len(tagged.list))
			for _, s := range tagged.list {
				store.WriteString(s + "\x00")
			}
		}
		n = 3
	}
	var b bytes.Buffer
	b.Write([]byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0})
	_ = binary.Write(&b, binary.BigEndian, uint32(n))
	_ = binary.Write(&b, binary.BigEndian, uint32(store.Len()))
	b.Write(entries.Bytes())
	b.Write(store.Bytes())
	return b.Bytes()
}

// rpm is an .rpm installing paths: the lead, an empty signature header padded
// to 8 bytes, and the header.
func rpm(paths ...string) []byte {
	lead := make([]byte, 96)
	copy(lead, []byte{0xed, 0xab, 0xee, 0xdb})
	sig := rpmHeaderBytes(nil)
	sig = append(sig, make([]byte, (8-len(sig)%8)%8)...)
	return append(append(lead, sig...), rpmHeaderBytes(paths)...)
}

// The release joins skein-engine, built on each system's runner, into what
// GoReleaser makes, and gate carries holds that join: four archives each with
// skein and skein-engine at the top, each Linux one statically linked, and a
// .deb and an .rpm for each Linux arch putting /usr/bin/skein-engine. The
// plants: an archive without skein-engine, a Linux engine that names an
// interpreter, a .deb and an .rpm without it, and a package missing.
//
// What it costs when this fails: a release goes out whose archives or
// packages carry no skein-engine, or a Linux one that needs a glibc the
// machine may not have.
func TestEveryArchiveAndPackageCarriesTheEngineAndLinuxsIsStatic(t *testing.T) {
	t.Parallel()
	static, dynamic := elfProgram(t, elf.PT_LOAD), elfProgram(t, elf.PT_INTERP)
	if notStatic(static) != "" || !strings.Contains(notStatic(dynamic), "interpreter") {
		t.Fatalf("the ELF stand-ins: static %q, dynamic %q", notStatic(static), notStatic(dynamic))
	}
	engine := "/usr/bin/skein-engine"
	whole := map[string][]byte{
		"skein_1.0.0_darwin_amd64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": []byte("mach-o"), "README.md": nil}),
		"skein_1.0.0_darwin_arm64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": []byte("mach-o")}),
		"skein_1.0.0_linux_amd64.tar.gz":  tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": static}),
		"skein_1.0.0_linux_arm64.tar.gz":  tarBytes(t, map[string][]byte{"./skein": nil, "./skein-engine": static}),
		"skein_1.0.0_linux_amd64.deb":     deb(t, "/usr/bin/skein-hook", engine),
		"skein_1.0.0_linux_arm64.deb":     deb(t, "/usr/bin/skein-hook", engine),
		"skein_1.0.0_linux_amd64.rpm":     rpm("/usr/bin/skein-hook", engine, "/usr/share/doc/skein/LICENSE"),
		"skein_1.0.0_linux_arm64.rpm":     rpm("/usr/bin/skein-hook", engine),
	}
	run := func(name string, change map[string][]byte) (int, string) {
		t.Helper()
		dist := filepath.Join(isolate.TempDir(t), "dist")
		if err := os.MkdirAll(dist, 0o750); err != nil {
			t.Fatal(err)
		}
		for file, body := range whole {
			if b, ok := change[file]; ok {
				body = b
			}
			if body == nil {
				continue
			}
			if err := os.WriteFile(filepath.Join(dist, file), body, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var out, errs bytes.Buffer
		code := carries(dist, &lines{w: &out}, &lines{w: &errs})
		t.Logf("%s: exit %d\n%s%s", name, code, out.String(), errs.String())
		return code, errs.String()
	}
	if code, said := run("the whole release", nil); code != 0 {
		t.Errorf("the whole release: exit %d\n%s", code, said)
	}
	for _, plant := range []struct {
		name   string
		change map[string][]byte
		want   string
	}{
		{"an archive without skein-engine", map[string][]byte{"skein_1.0.0_darwin_arm64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil})}, "darwin_arm64.tar.gz does not carry skein and skein-engine"},
		{"a Linux engine with an interpreter", map[string][]byte{"skein_1.0.0_linux_amd64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": dynamic})}, "linux_amd64.tar.gz's skein-engine is not statically linked: it names an interpreter"},
		{"a .deb without it", map[string][]byte{"skein_1.0.0_linux_arm64.deb": deb(t, "/usr/bin/skein-hook")}, "linux_arm64.deb puts no /usr/bin/skein-engine"},
		{"an .rpm without it", map[string][]byte{"skein_1.0.0_linux_amd64.rpm": rpm("/usr/bin/skein-hook")}, "linux_amd64.rpm puts no /usr/bin/skein-engine"},
		{"an .rpm missing", map[string][]byte{"skein_1.0.0_linux_arm64.rpm": nil}, "holds 3 .deb and .rpm, want 4"},
	} {
		change := plant.change
		if code, said := run(plant.name, change); code != 1 || !strings.Contains(said, plant.want) {
			t.Errorf("%s: exit %d, want 1 naming %q:\n%s", plant.name, code, plant.want, said)
		}
	}
}
