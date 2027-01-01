package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/programs"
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
		d := path.Dir(p) + "/"
		if _, ok := at[d]; !ok {
			at[d] = int32(len(dirs))
			dirs = append(dirs, d)
		}
		bases, index = append(bases, path.Base(p)), append(index, at[d])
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

// A release carries skein-engine and skein-hook, which GoReleaser builds, and
// skein-database, built on each system's runner and joined in, and gate carries
// holds it: four archives each with skein and the three at the top, each Linux
// one statically linked, and a .deb and an .rpm for each Linux arch putting the
// three in /usr/bin, the .rpm without skein-hook. The plants, for each of the three: an archive without it, a
// Linux one that names an interpreter, a .deb and an .rpm without it; and an archive without skein, a package
// missing, a .deb and an .rpm without one program's icon, and an .rpm with skein-hook, a program or a folder.
//
// What it costs when this fails: a release goes out whose archives or
// packages lack one of the programs skein runs, or carry a Linux one that
// needs a glibc the machine may not have.
func TestEveryArchiveAndPackageCarriesEachProgramAndLinuxsAreStatic(t *testing.T) {
	t.Parallel()
	static, dynamic := elfProgram(t, elf.PT_LOAD), elfProgram(t, elf.PT_INTERP)
	if notStatic(static) != "" || !strings.Contains(notStatic(dynamic), "interpreter") {
		t.Fatalf("the ELF stand-ins: static %q, dynamic %q", notStatic(static), notStatic(dynamic))
	}
	hook, engine := "/usr/bin/skein-hook", "/usr/bin/skein-engine"
	database := path.Join(path.Dir(engine), "skein-database")
	mach := []byte("mach-o")
	// each package's desktop entries and icons, and the same without the last
	var desktop []string
	for _, p := range programs.All() {
		for _, file := range shown(p) {
			desktop = append(desktop, "/share/"+file)
		}
	}
	lacking, last := desktop[:len(desktop)-1], desktop[len(desktop)-1]
	with := func(more []string, paths ...string) []string { return slices.Concat(paths, more) }
	whole := map[string][]byte{
		"skein_1.0.0_darwin_amd64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": mach, "skein-database": mach, "skein-hook": mach, "README.md": nil}),
		"skein_1.0.0_darwin_arm64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": mach, "skein-database": mach, "skein-hook": mach}),
		"skein_1.0.0_linux_amd64.tar.gz":  tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": static, "skein-database": static, "skein-hook": static}),
		"skein_1.0.0_linux_arm64.tar.gz":  tarBytes(t, map[string][]byte{"./skein": nil, "./skein-engine": static, "./skein-database": static, "./skein-hook": static}),
		"skein_1.0.0_linux_amd64.deb":     deb(t, with(desktop, hook, engine, database)...),
		"skein_1.0.0_linux_arm64.deb":     deb(t, with(desktop, hook, engine, database)...),
		"skein_1.0.0_linux_amd64.rpm":     rpm(with(desktop, engine, database, "/usr/share/doc/skein/LICENSE")...),
		"skein_1.0.0_linux_arm64.rpm":     rpm(with(desktop, engine, database)...),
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
	type plant struct {
		name   string
		change map[string][]byte
		want   string
	}
	plants := []plant{
		{"an archive without skein", map[string][]byte{"skein_1.0.0_darwin_arm64.tar.gz": tarBytes(t, map[string][]byte{"skein-engine": mach, "skein-database": mach, "skein-hook": mach})}, "darwin_arm64.tar.gz does not carry skein at its top"},
		{"an .rpm missing", map[string][]byte{"skein_1.0.0_linux_arm64.rpm": nil}, "holds 3 .deb and .rpm, want 4"},
		{"a .deb without an icon", map[string][]byte{"skein_1.0.0_linux_arm64.deb": deb(t, with(lacking, hook, engine, database)...)}, "arm64.deb holds no " + path.Base(last)},
		{"an .rpm without an icon", map[string][]byte{"skein_1.0.0_linux_amd64.rpm": rpm(with(lacking, engine, database)...)}, "amd64.rpm holds no " + path.Base(last)},
		{"an .rpm with skein-hook", map[string][]byte{"skein_1.0.0_linux_amd64.rpm": rpm(with(desktop, hook, engine, database)...)}, "amd64.rpm puts " + hook + ","},
		{"an .rpm with the old folder", map[string][]byte{"skein_1.0.0_linux_amd64.rpm": rpm(with(desktop, hook+"/skein", engine, database)...)}, "amd64.rpm puts " + hook + ","},
	}
	// without is an archive's programs, each with the bytes given, but one
	without := func(gone string, body []byte) map[string][]byte {
		files := map[string][]byte{"skein": nil}
		for _, p := range joined() {
			if p != gone {
				files[p] = body
			}
		}
		return files
	}
	for _, lost := range []string{engine, database, hook} {
		gone := path.Base(lost)
		kept := slices.DeleteFunc([]string{hook, engine, database}, func(p string) bool { return p == lost })
		linked := without(gone, static)
		linked[gone] = dynamic
		plants = append(plants,
			plant{"an archive without " + gone, map[string][]byte{"skein_1.0.0_darwin_arm64.tar.gz": tarBytes(t, without(gone, mach))}, "arm64.tar.gz does not carry " + gone + " at its top"},
			plant{"a Linux " + gone + " with an interpreter", map[string][]byte{"skein_1.0.0_linux_amd64.tar.gz": tarBytes(t, linked)}, "amd64.tar.gz's " + gone + " is not statically linked: it names an interpreter"},
			plant{"a .deb without " + gone, map[string][]byte{"skein_1.0.0_linux_arm64.deb": deb(t, with(desktop, kept...)...)}, "arm64.deb puts no " + lost})
		if lost == hook {
			continue // the .rpm is to be without it
		}
		kept = slices.DeleteFunc(kept, func(p string) bool { return p == hook })
		plants = append(plants, plant{"an .rpm without " + gone, map[string][]byte{"skein_1.0.0_linux_amd64.rpm": rpm(with(desktop, kept...)...)}, "amd64.rpm puts no " + lost})
	}
	for _, plant := range plants {
		if code, said := run(plant.name, plant.change); code != 1 || !strings.Contains(said, plant.want) || strings.Count(said, "\n") != 1 {
			t.Errorf("%s: exit %d, want 1 naming %q and nothing else:\n%s", plant.name, code, plant.want, said)
		}
	}
}
