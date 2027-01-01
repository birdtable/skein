package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/kernel/programs"
	kernelspec "github.com/birdtable/skein/internal/kernel/spec"
)

// joined is the programs each archive and package carries beside skein:
// skein-engine and skein-hook, which GoReleaser builds, and skein-database,
// which the release's engine jobs build with cgo and it joins in.
func joined() []string {
	return []string{kernelspec.EngineProgram, kernelspec.DatabaseProgram, kernelspec.HookProgram}
}

// carries holds what GoReleaser made in dist to carrying the joined programs:
// each of the four archives holds skein and each of them at its top, each .deb
// and .rpm puts each in /usr/bin, but skein-hook in no .rpm, and holds the
// desktop entry and the icon of every program a person is shown, and each one in
// a Linux archive is statically linked, so the packages depend on no glibc or
// libstdc++. It reads every file itself and starts nothing.
func carries(dist string, o, e *lines) int {
	var faults []string
	archives, _ := filepath.Glob(filepath.Join(dist, "*.tar.gz")) //nolint:errcheck // the pattern is fixed and well formed
	if len(archives) != 4 {
		faults = append(faults, fmt.Sprintf("%s holds %d archives, want 4", dist, len(archives)))
	}
	for _, a := range archives {
		faults = append(faults, archiveFaults(a)...)
	}
	packages := 0
	for _, kind := range []struct {
		pattern string
		files   func(string) ([]string, error)
		without string
	}{{"*.deb", debFiles, ""}, {"*.rpm", rpmFiles, kernelspec.HookProgram}} {
		got, _ := filepath.Glob(filepath.Join(dist, kind.pattern)) //nolint:errcheck // the pattern is fixed and well formed
		for _, p := range got {
			packages++
			files, err := kind.files(p)
			faults = append(faults, packageFaults(p, kind.without, files, err)...)
		}
	}
	if packages != 4 {
		faults = append(faults, fmt.Sprintf("%s holds %d .deb and .rpm, want 4", dist, packages))
	}
	for _, f := range faults {
		e.f("carries: %s\n", f)
	}
	if len(faults) > 0 {
		return 1
	}
	o.f("carries: %d archives and %d packages each carry %s, the .rpm no %s; each Linux one is statically linked\n", len(archives), packages, strings.Join(joined(), ", "), kernelspec.HookProgram)
	return 0
}

// archiveFaults is what the archive at path a lacks: skein or a joined program
// at its top, or, in a Linux one, a joined program that is static.
func archiveFaults(a string) []string {
	names, programs, err := tarGz(a, joined()...)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", a, err)}
	}
	var faults []string
	if !slices.Contains(names, "skein") {
		faults = append(faults, a+" does not carry skein at its top")
	}
	for _, p := range joined() {
		if !slices.Contains(names, p) {
			faults = append(faults, a+" does not carry "+p+" at its top")
			continue
		}
		if !strings.Contains(filepath.Base(a), "_linux_") {
			continue
		}
		if why := notStatic(programs[p]); why != "" {
			faults = append(faults, a+"'s "+p+" is not statically linked: "+why)
		}
	}
	return faults
}

// shown is the files a package holds of the program p so that a desktop shows
// its name and its icon, by their own names: go-nameplate's linux command says
// the folder of each, and TestDebContents holds the package to those folders.
func shown(p programs.Part) []string {
	return []string{p.Identifier + ".desktop", p.Identifier + ".svg"}
}

// packageFaults is each joined program the package at path p does not put in
// /usr/bin, anything it puts at the one it is to be without ("" for none), and
// each desktop entry and icon it lacks, from the files it holds, or that they
// could not be read. An .rpm is without skein-hook: rpm stops halfway where a
// package has a program and the disk the folder the releases up to v0.8.1 had.
func packageFaults(p, without string, files []string, err error) []string {
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", p, err)}
	}
	var faults []string
	for _, program := range joined() {
		at := "/usr/bin/" + program
		switch {
		case program != without && !slices.Contains(files, at):
			faults = append(faults, p+" puts no "+at)
		case program == without && slices.ContainsFunc(files, func(f string) bool { return f == at || strings.HasPrefix(f, at+"/") }):
			faults = append(faults, p+" puts "+at+", where an older release left a folder")
		}
	}
	for _, part := range programs.All() {
		for _, file := range shown(part) {
			if !slices.ContainsFunc(files, func(f string) bool { return path.Base(f) == file }) {
				faults = append(faults, p+" holds no "+file)
			}
		}
	}
	return faults
}

// tarGz is the name of each entry of the .tar.gz at path, without a leading
// ./, and the bytes of each one keep names.
func tarGz(path string, keep ...string) ([]string, map[string][]byte, error) {
	f, err := os.Open(path) //nolint:gosec // an archive the release built, named by the caller
	if err != nil {
		return nil, nil, err
	}
	defer f.Close() //nolint:errcheck // read only
	return tarOf(f, keep...)
}

// tarOf reads the gzipped tar in r, as tarGz does.
func tarOf(r io.Reader, keep ...string) ([]string, map[string][]byte, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, err
	}
	var names []string
	kept := map[string][]byte{}
	t := tar.NewReader(z)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return names, kept, nil
		}
		if err != nil {
			return nil, nil, err
		}
		name := strings.TrimPrefix(h.Name, "./")
		names = append(names, name)
		if slices.Contains(keep, name) {
			if kept[name], err = io.ReadAll(io.LimitReader(t, 512<<20)); err != nil {
				return nil, nil, err
			}
		}
	}
}

// notStatic is why the ELF program in b is not statically linked: it names
// an interpreter, or a shared library it needs; "" when it is static.
func notStatic(b []byte) string {
	f, err := elf.NewFile(bytes.NewReader(b))
	if err != nil {
		return "not an ELF program: " + err.Error()
	}
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			return "it names an interpreter"
		}
	}
	if libs, err := f.ImportedLibraries(); err != nil || len(libs) > 0 {
		return fmt.Sprintf("it needs %v (%v)", libs, err)
	}
	return ""
}

// debFiles is each path a .deb installs: its data.tar.gz's entries, as
// absolute paths. A .deb is an ar archive; nfpm writes data.tar.gz.
func debFiles(path string) ([]string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a package the release built, named by the caller
	if err != nil {
		return nil, err
	}
	rest, ok := bytes.CutPrefix(b, []byte("!<arch>\n"))
	if !ok {
		return nil, errors.New("not an ar archive")
	}
	for len(rest) >= 60 {
		name := strings.TrimSuffix(strings.TrimSpace(string(rest[:16])), "/")
		size, err := strconv.Atoi(strings.TrimSpace(string(rest[48:58])))
		if err != nil || size < 0 || 60+size > len(rest) {
			return nil, fmt.Errorf("a broken ar member header: %q", rest[:60])
		}
		body := rest[60 : 60+size]
		if name == "data.tar.gz" {
			names, _, err := tarOf(bytes.NewReader(body))
			var out []string
			for _, n := range names {
				out = append(out, "/"+n)
			}
			return out, err
		}
		rest = rest[60+size+size%2:]
	}
	return nil, errors.New("no data.tar.gz in it")
}

// rpmFiles is each path an .rpm installs, from its header's directory names,
// base names and the index joining them (tags 1118, 1117 and 1116), after the
// 96-byte lead and the signature header, which is padded to 8 bytes.
func rpmFiles(path string) ([]string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a package the release built, named by the caller
	if err != nil {
		return nil, err
	}
	if len(b) < 96 || !bytes.HasPrefix(b, []byte{0xed, 0xab, 0xee, 0xdb}) {
		return nil, errors.New("not an rpm")
	}
	_, n, err := rpmHeader(b[96:])
	if err != nil {
		return nil, fmt.Errorf("its signature: %w", err)
	}
	at := 96 + n + (8-n%8)%8
	if at > len(b) {
		return nil, errors.New("its signature runs past its end")
	}
	tags, _, err := rpmHeader(b[at:])
	if err != nil {
		return nil, fmt.Errorf("its header: %w", err)
	}
	dirs, bases, index := tags[1118].strings, tags[1117].strings, tags[1116].ints
	if len(bases) != len(index) {
		return nil, fmt.Errorf("%d base names and %d directory indexes", len(bases), len(index))
	}
	var out []string
	for i, base := range bases {
		if int(index[i]) >= len(dirs) {
			return nil, fmt.Errorf("a directory index %d past its %d directories", index[i], len(dirs))
		}
		out = append(out, dirs[index[i]]+base)
	}
	return out, nil
}

// rpmTag is a header entry's value: a string array or an int32 array.
type rpmTag struct {
	strings []string
	ints    []int32
}

// rpmHeader reads the rpm header at the start of b: its string-array (8)
// and int32 (4) entries by tag, and how many bytes it takes.
func rpmHeader(b []byte) (map[int32]rpmTag, int, error) {
	if len(b) < 16 || !bytes.HasPrefix(b, []byte{0x8e, 0xad, 0xe8, 0x01}) {
		return nil, 0, errors.New("no header magic")
	}
	count, size := int(binary.BigEndian.Uint32(b[8:12])), int(binary.BigEndian.Uint32(b[12:16]))
	end := 16 + 16*count + size
	if count < 0 || size < 0 || end > len(b) {
		return nil, 0, errors.New("a header longer than the file")
	}
	store := b[16+16*count : end]
	tags := map[int32]rpmTag{}
	for i := range count {
		tag, v, err := rpmEntry(b[16+16*i:32+16*i], store)
		if err != nil {
			return nil, 0, err
		}
		if v != nil {
			tags[tag] = *v
		}
	}
	return tags, end, nil
}

// rpmEntry is one 16-byte header entry's tag and its value read from the
// store: a string array (8) or int32s (4); nil for any other type.
func rpmEntry(ent, store []byte) (int32, *rpmTag, error) {
	tag, typ := int32(binary.BigEndian.Uint32(ent[0:4])), binary.BigEndian.Uint32(ent[4:8]) //nolint:gosec // rpm's tags are int32
	off, cnt := int(binary.BigEndian.Uint32(ent[8:12])), int(binary.BigEndian.Uint32(ent[12:16]))
	if off < 0 || off > len(store) {
		return 0, nil, fmt.Errorf("tag %d's data past the store", tag)
	}
	var v rpmTag
	switch typ {
	case 8: // a string array, each ended by a zero byte
		data := store[off:]
		for range cnt {
			s, rest, ok := bytes.Cut(data, []byte{0})
			if !ok {
				return 0, nil, fmt.Errorf("tag %d's strings run past the store", tag)
			}
			v.strings, data = append(v.strings, string(s)), rest
		}
	case 4: // int32s
		if cnt < 0 || off+4*cnt > len(store) {
			return 0, nil, fmt.Errorf("tag %d's numbers run past the store", tag)
		}
		for j := range cnt {
			v.ints = append(v.ints, int32(binary.BigEndian.Uint32(store[off+4*j:]))) //nolint:gosec // rpm's int32 type
		}
	default:
		return tag, nil, nil
	}
	return tag, &v, nil
}
