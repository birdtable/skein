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

// packaging is the repo's own folder of what a system's archive adds.
var packaging = filepath.Join("..", "..", "..", "packaging") //nolint:gochecknoglobals // a path

// appArchive is what the archive a holds by its layout in packaging, with a
// stand-in for each program, and where the Engine and the app's list are in it.
func appArchive(t *testing.T, a string) (files map[string][]byte, engine, list string) {
	t.Helper()
	l, err := readLayout(layoutFor(packaging, a))
	if err != nil {
		t.Fatal(err)
	}
	files = map[string][]byte{"README.md": nil}
	for name, b := range l.files {
		if files[name] = b; bytes.Contains(b, []byte("CFBundleIdentifier")) {
			list = name
		}
	}
	for name, to := range l.links {
		files[name], files[to] = []byte(linkTo+to), []byte("a program")
	}
	return files, l.links["skein-engine"], list
}

// A release carries skein-engine, which GoReleaser builds, and skein-database,
// built on each system's runner and joined in, and gate carries holds it: four
// archives each with skein and both at the top, each Linux one statically
// linked, and a .deb and an .rpm for each Linux arch putting both in /usr/bin.
// One with a layout in packaging holds the
// three in its app, with its name, icon and identifier, and a link to each at its top. The plants, for each of the two: an archive without it, a Linux one that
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
	const inApp = "skein_1.0.0_darwin_arm64.tar.gz"
	app, appEngine, appList := appArchive(t, inApp)
	whole := map[string][]byte{
		"skein_1.0.0_darwin_amd64.tar.gz": tarBytes(t, app),
		inApp:                             tarBytes(t, app),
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
		code := carries(dist, packaging, &lines{w: &out}, &lines{w: &errs})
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
	// each part of the app and each link beside it, taken out of an archive or changed in it
	without := func(name string, instead []byte) map[string][]byte {
		files := maps.Clone(app)
		if delete(files, name); instead != nil {
			files[name] = instead
		}
		return map[string][]byte{inApp: tarBytes(t, files)}
	}
	plants = append(plants,
		plant{"no Engine in the app", without(appEngine, nil), "does not carry " + appEngine},
		plant{"no link for an old login item", without("skein-engine", nil), "does not carry skein-engine at its top as a link"},
		plant{"a link that leads elsewhere", without("skein", []byte(linkTo+"Skein")), `it leads to "Skein"`},
		plant{"another list", without(appList, []byte("<plist/>")), "does not carry " + appList})
	for _, plant := range plants {
		if code, said := run(plant.name, plant.change); code != 1 || !strings.Contains(said, plant.want) || strings.Count(said, "\n") != 1 {
			t.Errorf("%s: exit %d, want 1 naming %q and nothing else:\n%s", plant.name, code, plant.want, said)
		}
	}
}

// The app's own name, icon and identifier are read out of the archive's
// files, and each one missing or changed is named.
//
// What it costs when this fails: an app under another identifier or with no
// icon is released, and a person allows skein to run at login all over again.
func TestAnAppSaysItsNameIconAndIdentifier(t *testing.T) {
	t.Parallel()
	files, _, list := appArchive(t, "skein_1.0.0_darwin_arm64.tar.gz")
	if err := saysItsApp(files); err != nil {
		t.Errorf("the repo's own: %v", err)
	}
	for _, c := range []struct{ old, to, want string }{
		{"dev.skein", "dev.other", `CFBundleIdentifier is "dev.other"`},
		{"<key>CFBundleName</key>", "<key>Other</key>", `CFBundleName is ""`},
		{"<key>CFBundleIconFile</key>", "<key>Other</key>", "no icon is called"},
		{"CFBundleIdentifier", "Other", "nothing in it says"},
		{"</dict>", "", "can't be read"},
	} {
		changed := maps.Clone(files)
		if changed[list] = bytes.Replace(files[list], []byte(c.old), []byte(c.to), 1); bytes.Equal(changed[list], files[list]) {
			t.Fatalf("the list holds no %q", c.old)
		}
		if err := saysItsApp(changed); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q as %q: %v, want %q", c.old, c.to, err, c.want)
		}
	}
}
