package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// shortReach is how many entries of the table of addresses (the GOT) an
	// object of arm64 built with -fpic can reach: 32 KB of 8 bytes each.
	shortReach = 32 << 10 / 8
	// shortRoom is the most entries a program that links such an object may
	// hold, 80% of its reach, so the edge shows before a release meets it.
	shortRoom = shortReach * 80 / 100
	// relocSize is the size of one relocation of a 64-bit object.
	relocSize = 24
)

// engineTable prints how many entries the table of addresses of the Linux
// program at engine, skein-engine or skein-database, holds, and how many places in libs, the static
// libraries it is linked from, reach only the table's start. With any such
// place, an engine past 80% of that reach is red: one entry too many and the
// release's link fails, or fails only for the symbols that fall behind it. An
// engine that is not statically linked is red too, by carries' own test.
func engineTable(engine string, libs []string, o, e *lines) int {
	program, err := os.ReadFile(engine) //nolint:gosec // the engine the build just wrote, named by the caller
	if err != nil {
		e.f("engine-table: %v\n", err)
		return 1
	}
	if why := notStatic(program); why != "" {
		e.f("engine-table: %s is not statically linked: %s\n", engine, why)
		return 1
	}
	o.f("engine-table: %s is statically linked\n", filepath.Base(engine))
	name := filepath.Base(engine)
	entries, err := tableEntries(engine)
	if err != nil {
		e.f("engine-table: %s: %v\n", engine, err)
		return 1
	}
	short := 0
	for _, lib := range libs {
		n, err := shortUses(lib)
		if err != nil {
			e.f("engine-table: %s: %v\n", lib, err)
			return 1
		}
		if n > 0 {
			o.f("engine-table: %s reaches only the first %d entries, in %d places\n", filepath.Base(lib), shortReach, n)
		}
		short += n
	}
	switch {
	case short == 0:
		o.f("engine-table: %s: %d entries; none of the %d libraries reaches only the first %d, so that limit is not there\n", name, entries, len(libs), shortReach)
		return 0
	case entries > shortRoom:
		e.f("engine-table: %s: %d entries, past %d, 80%% of the %d its libraries reach: link it in an image whose libc.a reaches them all (release.yml's engine-image)\n", name, entries, shortRoom, shortReach)
		return 1
	}
	o.f("engine-table: %s: %d entries of the %d its libraries reach, room for %d more\n", name, entries, shortReach, shortReach-entries)
	return 0
}

// tableEntries is the number of entries in the .got of the program at path.
func tableEntries(path string) (int, error) {
	f, err := elf.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close() //nolint:errcheck // read only
	s := f.Section(".got")
	if s == nil {
		return 0, errors.New("it has no .got section to count")
	}
	return int(s.Size / 8), nil //nolint:gosec // a section's size, far under an int
}

// shortUses is how many relocations of the static library at path reach only
// the start of the table (R_AARCH64_LD64_GOTPAGE_LO15). A linker script in a
// library's place, as libm.a is, names other files and holds none.
func shortUses(path string) (int, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a library of the build's own toolchain, named by the caller
	if err != nil {
		return 0, err
	}
	if bytes.HasPrefix(b, []byte("/* GNU ld script")) {
		return 0, nil
	}
	if bytes.HasPrefix(b, []byte(elf.ELFMAG)) { // one object under a library's name, as glibc's libmcheck.a is
		return shortIn(b)
	}
	rest, ok := bytes.CutPrefix(b, []byte("!<arch>\n"))
	if !ok {
		return 0, errors.New("not a static library")
	}
	uses := 0
	for len(rest) >= 60 {
		size, err := strconv.Atoi(strings.TrimSpace(string(rest[48:58])))
		if err != nil || size < 0 || 60+size > len(rest) {
			return 0, fmt.Errorf("a broken member header: %q", rest[:60])
		}
		if body := rest[60 : 60+size]; bytes.HasPrefix(body, []byte(elf.ELFMAG)) {
			n, err := shortIn(body)
			if err != nil {
				return 0, err
			}
			uses += n
		}
		rest = rest[min(60+size+size%2, len(rest)):]
	}
	return uses, nil
}

// shortIn is shortUses for one object.
func shortIn(object []byte) (int, error) {
	f, err := elf.NewFile(bytes.NewReader(object))
	if err != nil {
		return 0, err
	}
	if f.Machine != elf.EM_AARCH64 {
		return 0, nil
	}
	uses := 0
	for _, s := range f.Sections {
		if s.Type != elf.SHT_RELA { //nolint:misspell // ELF's own word
			continue
		}
		relocs, err := s.Data()
		if err != nil {
			return 0, err
		}
		for ; len(relocs) >= relocSize; relocs = relocs[relocSize:] {
			if elf.R_AARCH64(elf.R_TYPE64(binary.LittleEndian.Uint64(relocs[8:]))) == elf.R_AARCH64_LD64_GOTPAGE_LO15 {
				uses++
			}
		}
	}
	return uses, nil
}
