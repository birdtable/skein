package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"maps"
	"os"
	"path"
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

// linkTo is an entry of tarBytes that is a link, by where it leads.
const linkTo = "link to "

// tarBytes is a gzipped tar of files, each name with its bytes.
func tarBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for name, body := range files {
		h := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}
		if to, ok := strings.CutPrefix(string(body), linkTo); ok {
			h.Typeflag, h.Linkname, h.Size, body = tar.TypeSymlink, to, 0, nil
		}
		if err := w.WriteHeader(h); err != nil {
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

// macArchive is what a Mac's archive holds: Skein.app, with packaging's own
// list, icon and links and a stand-in for each program.
func macArchive(t *testing.T) map[string][]byte {
	t.Helper()
	from := filepath.Join("..", "..", "..", "packaging", "darwin")
	files := map[string][]byte{"README.md": nil}
	for _, rel := range []string{"skein-app/Skein.app/Contents/Info.plist", "skein-app/Skein.app/Contents/Resources/Skein.icns"} {
		b, err := os.ReadFile(filepath.Join(from, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		files[rel] = b
	}
	for name, program := range map[string]string{"skein": "Skein", "skein-engine": "Skein Engine", "skein-database": "Skein Database"} {
		at := "skein-app/Skein.app/Contents/MacOS/" + program
		if to, err := os.Readlink(filepath.Join(from, "links", name)); err != nil || filepath.ToSlash(to) != at {
			t.Errorf("packaging's link %s leads to %q, want %q: %v", name, to, at, err)
		}
		files[at], files[name] = []byte("mach-o"), []byte(linkTo+at)
	}
	return files
}

// A release carries skein-engine, which GoReleaser builds, and skein-database,
// built on each system's runner and joined in, and gate carries holds it: four
// archives each with skein and both at the top, each Linux one statically
// linked, and a .deb and an .rpm for each Linux arch putting both in /usr/bin.
// A Mac's holds the three in Skein.app, with its name, icon and identifier,
// and a link to each at its top. The plants, for each of the two: an archive without it, a Linux one that
// names an interpreter, a .deb and an .rpm without it; and an archive without
// skein, and a package missing.
//
// What it costs when this fails: a release goes out whose archives or
// packages lack skein-engine or skein-database, or carry a Linux one that
// needs a glibc the machine may not have.
func TestEveryArchiveAndPackageCarriesBothProgramsAndLinuxsAreStatic(t *testing.T) {
	t.Parallel()
	static, dynamic := elfProgram(t, elf.PT_LOAD), elfProgram(t, elf.PT_INTERP)
	if notStatic(static) != "" || !strings.Contains(notStatic(dynamic), "interpreter") {
		t.Fatalf("the ELF stand-ins: static %q, dynamic %q", notStatic(static), notStatic(dynamic))
	}
	hook, engine := "/usr/bin/skein-hook", "/usr/bin/skein-engine"
	database := path.Join(path.Dir(engine), "skein-database")
	mac := macArchive(t)
	whole := map[string][]byte{
		"skein_1.0.0_darwin_amd64.tar.gz": tarBytes(t, mac),
		"skein_1.0.0_darwin_arm64.tar.gz": tarBytes(t, mac),
		"skein_1.0.0_linux_amd64.tar.gz":  tarBytes(t, map[string][]byte{"skein": nil, "skein-engine": static, "skein-database": static}),
		"skein_1.0.0_linux_arm64.tar.gz":  tarBytes(t, map[string][]byte{"./skein": nil, "./skein-engine": static, "./skein-database": static}),
		"skein_1.0.0_linux_amd64.deb":     deb(t, hook, engine, database),
		"skein_1.0.0_linux_arm64.deb":     deb(t, hook, engine, database),
		"skein_1.0.0_linux_amd64.rpm":     rpm(hook, engine, database, "/usr/share/doc/skein/LICENSE"),
		"skein_1.0.0_linux_arm64.rpm":     rpm(hook, engine, database),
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
		{"an archive without skein", map[string][]byte{"skein_1.0.0_linux_arm64.tar.gz": tarBytes(t, map[string][]byte{"skein-engine": static, "skein-database": static})}, "linux_arm64.tar.gz does not carry skein at its top"},
		{"an .rpm missing", map[string][]byte{"skein_1.0.0_linux_arm64.rpm": nil}, "holds 3 .deb and .rpm, want 4"},
	}
	for _, two := range [][2]string{{engine, database}, {database, engine}} {
		gone, kept := path.Base(two[0]), path.Base(two[1])
		plants = append(plants,
			plant{"an archive without " + gone, map[string][]byte{"skein_1.0.0_linux_arm64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil, kept: static})}, "arm64.tar.gz does not carry " + gone + " at its top"},
			plant{"a Linux " + gone + " with an interpreter", map[string][]byte{"skein_1.0.0_linux_amd64.tar.gz": tarBytes(t, map[string][]byte{"skein": nil, gone: dynamic, kept: static})}, "amd64.tar.gz's " + gone + " is not statically linked: it names an interpreter"},
			plant{"a .deb without " + gone, map[string][]byte{"skein_1.0.0_linux_arm64.deb": deb(t, hook, two[1])}, "arm64.deb puts no " + two[0]},
			plant{"an .rpm without " + gone, map[string][]byte{"skein_1.0.0_linux_amd64.rpm": rpm(hook, two[1])}, "amd64.rpm puts no " + two[0]})
	}
	// each part of Skein.app and each link beside it, taken out of a Mac's archive or changed in it
	without := func(name string, instead []byte) map[string][]byte {
		files := maps.Clone(mac)
		if delete(files, name); instead != nil {
			files[name] = instead
		}
		return map[string][]byte{"skein_1.0.0_darwin_arm64.tar.gz": tarBytes(t, files)}
	}
	list := mac["skein-app/Skein.app/Contents/Info.plist"]
	plants = append(plants,
		plant{"no Engine in the app", without("skein-app/Skein.app/Contents/MacOS/Skein Engine", nil), "does not carry skein-app/Skein.app/Contents/MacOS/Skein Engine"},
		plant{"no link for an old login item", without("skein-engine", nil), "does not carry skein-engine at its top as a link"},
		plant{"a link that leads elsewhere", without("skein", []byte(linkTo+"Skein")), `it leads to "Skein"`},
		plant{"no icon", without("skein-app/Skein.app/Contents/Resources/Skein.icns", nil), "does not carry an icon"},
		plant{"no list", without("skein-app/Skein.app/Contents/Info.plist", nil), "Info.plist can't be read"},
		plant{"another identifier", without("skein-app/Skein.app/Contents/Info.plist", bytes.Replace(list, []byte("dev.skein"), []byte("dev.other"), 1)), `CFBundleIdentifier is "dev.other"`},
		plant{"another name", without("skein-app/Skein.app/Contents/Info.plist", bytes.Replace(list, []byte("<key>CFBundleName</key><string>Skein"), []byte("<key>CFBundleName</key><string>skein"), 1)), `CFBundleName is "skein"`})
	for _, plant := range plants {
		if code, said := run(plant.name, plant.change); code != 1 || !strings.Contains(said, plant.want) || strings.Count(said, "\n") != 1 {
			t.Errorf("%s: exit %d, want 1 naming %q and nothing else:\n%s", plant.name, code, plant.want, said)
		}
	}
}
