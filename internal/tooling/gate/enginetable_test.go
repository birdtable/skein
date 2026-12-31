package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// arm64ELF is a 64-bit arm64 ELF file with a .got of entries entries and one
// relocation of each kind in relocs.
func arm64ELF(t *testing.T, entries int, relocs ...elf.R_AARCH64) []byte {
	t.Helper()
	const names = "\x00.got\x00.reloc.text\x00.shstrtab\x00"
	var table bytes.Buffer
	for _, r := range relocs {
		if err := binary.Write(&table, binary.LittleEndian, elf.Rela64{Info: elf.R_INFO(1, uint32(r))}); err != nil {
			t.Fatal(err)
		}
	}
	got := make([]byte, entries*8)
	at := uint64(64)
	section := func(name string, kind elf.SectionType, size int) elf.Section64 {
		s := elf.Section64{Name: uint32(strings.Index(names, name)), Type: uint32(kind), Off: at, Size: uint64(size), Addralign: 1}
		at += uint64(size)
		return s
	}
	sections := []elf.Section64{
		{},
		section(".got", elf.SHT_PROGBITS, len(got)),
		section(".reloc.text", elf.SHT_RELA, table.Len()), //nolint:misspell // ELF's own word
		section(".shstrtab", elf.SHT_STRTAB, len(names)),
	}
	head := elf.Header64{
		Type: uint16(elf.ET_REL), Machine: uint16(elf.EM_AARCH64), Version: uint32(elf.EV_CURRENT),
		Shoff: at, Ehsize: 64, Shentsize: 64, Shnum: uint16(len(sections)), Shstrndx: 3,
	}
	copy(head.Ident[:], elf.ELFMAG)
	head.Ident[elf.EI_CLASS], head.Ident[elf.EI_DATA], head.Ident[elf.EI_VERSION] = byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)
	var out bytes.Buffer
	for _, part := range []any{head, got, table.Bytes(), []byte(names), sections} {
		if err := binary.Write(&out, binary.LittleEndian, part); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

// library writes a static library named name that holds objects, and returns its path.
func library(t *testing.T, dir, name string, objects ...[]byte) string {
	t.Helper()
	b := []byte("!<arch>\n")
	for i, o := range objects {
		b = fmt.Appendf(b, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", fmt.Sprintf("%d.o/", i), 0, 0, 0, "644", len(o))
		b = append(b, o...)
		if len(o)%2 == 1 {
			b = append(b, '\n')
		}
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The drain's check of the arm64 engine prints the size of its table of
// addresses, and is red before the engine outgrows what its libc.a reaches.
//
// What it costs when this fails: a release is tagged and can't be published,
// since its arm64 engine doesn't link, as v0.5.1's did not.
func TestTheEnginesTableIsHeldToWhatItsLibrariesReach(t *testing.T) {
	t.Parallel()
	const short, long = elf.R_AARCH64_LD64_GOTPAGE_LO15, elf.R_AARCH64_LD64_GOT_LO12_NC
	for _, c := range []struct {
		name    string
		entries int
		libc    []elf.R_AARCH64
		code    int
		says    string
	}{
		{"a libc.a that reaches every entry has no limit", 9000, []elf.R_AARCH64{long}, 0, "skein-engine: 9000 entries; none of the 3 libraries reaches only the first 4096"},
		{"a short reach with room left", 3276, []elf.R_AARCH64{long, short}, 0, "skein-engine: 3276 entries of the 4096 its libraries reach, room for 820 more"},
		{"a short reach past 80%", 3277, []elf.R_AARCH64{short}, 1, "skein-engine: 3277 entries, past 3276"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := isolate.TempDir(t)
			engine := filepath.Join(dir, "skein-engine")
			if err := os.WriteFile(engine, arm64ELF(t, c.entries), 0o600); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(dir, "libm.a")
			if err := os.WriteFile(script, []byte("/* GNU ld script\n*/\nGROUP ( libm-2.39.a )\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			object := filepath.Join(dir, "libmcheck.a")
			if err := os.WriteFile(object, arm64ELF(t, 0, long), 0o600); err != nil {
				t.Fatal(err)
			}
			libc := library(t, dir, "libc.a", []byte("odd"), arm64ELF(t, 0, long), arm64ELF(t, 0, c.libc...))
			var o, e bytes.Buffer
			code := run([]string{"engine-table", engine, libc, script, object}, &o, &e)
			if said := o.String() + e.String(); code != c.code || !strings.Contains(said, c.says) {
				t.Errorf("engine-table ended %d, want %d with %q:\n%s", code, c.code, c.says, said)
			}
		})
	}
}

// An engine that names an interpreter runs only where that glibc is.
//
// What it costs when this fails: a release whose arm64 engine starts on the
// build's own system and on few others.
func TestAnEngineThatIsNotStaticIsRed(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	engine := filepath.Join(dir, "skein-engine")
	if err := os.WriteFile(engine, elfProgram(t, elf.PT_INTERP), 0o600); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	if code := run([]string{"engine-table", engine, library(t, dir, "libc.a")}, &o, &e); code != 1 || !strings.Contains(e.String(), "not statically linked") {
		t.Errorf("engine-table ended %d for an engine with an interpreter:\n%s%s", code, o.String(), e.String())
	}
}
