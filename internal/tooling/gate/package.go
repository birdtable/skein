package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	kernelspec "github.com/birdtable/skein/internal/kernel/spec"
)

// releaseTargets is each system the release builds for, as <os>_<arch>.
func releaseTargets() []string {
	return []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"}
}

// releasePrograms is the two programs every archive carries, each from bin/<os>_<arch>/.
func releasePrograms() []string { return []string{"skein", kernelspec.EngineProgram} }

// releaseDocs is the files from the tree every archive carries beside the programs.
func releaseDocs() []string {
	return []string{"CHANGELOG.md", "LICENSE", "NOTICE", "README.md", "THIRD_PARTY_NOTICES"}
}

// releasePackaging is one run of gate package: the tree at root, the programs under bin, the
// folder out, the version, the commit's Unix time at, and the targets named.
type releasePackaging struct {
	root, bin, out, version, at string
	targets                     []string
}

// packageRelease writes skein_<version>_<os>_<arch>.tar.gz into out for each target (every
// release target when none is named, as a Mac's smoke-install names its own alone): the two
// programs from bin/<os>_<arch>/ and the docs from the tree at root, each named once at the top,
// in name order, owned by 0, at the commit's time at, and gzipped with no name and no time, so the
// same inputs make the same bytes. It refuses a target whose program is missing or empty, and a
// Linux skein-engine that is not statically linked, as the packages depend on no glibc.
func packageRelease(p releasePackaging, o, e *lines) int {
	root, bin, out, version, targets := p.root, p.bin, p.out, p.version, p.targets
	secs, err := strconv.ParseInt(p.at, 10, 64)
	if err != nil || version == "" || strings.ContainsAny(version, "/ ") {
		e.f("package: want a version and the commit's Unix time, got %q and %q\n", version, p.at)
		return 2
	}
	when := time.Unix(secs, 0).UTC()
	if err := os.MkdirAll(out, 0o750); err != nil {
		e.f("package: %v\n", err)
		return 1
	}
	if len(targets) == 0 {
		targets = releaseTargets()
	}
	var faults []string
	for _, target := range targets {
		if !slices.Contains(releaseTargets(), target) {
			faults = append(faults, fmt.Sprintf("%s is not a release target, want one of %v", target, releaseTargets()))
			continue
		}
		name, err := writeArchive(root, filepath.Join(bin, target), out, version, target, when)
		if err != nil {
			faults = append(faults, fmt.Sprintf("%s: %v", target, err))
			continue
		}
		o.f("package: %s\n", name)
	}
	for _, f := range faults {
		e.f("package: %s\n", f)
	}
	if len(faults) > 0 {
		return 1
	}
	return 0
}

// writeArchive writes one target's archive and names it.
func writeArchive(root, dir, out, version, target string, when time.Time) (string, error) {
	files, err := releaseFiles(root, dir, target)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression) //nolint:errcheck // a fixed, valid level
	t := tar.NewWriter(z)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		mode := int64(0o644)
		if slices.Contains(releasePrograms(), n) {
			mode = 0o755
		}
		h := &tar.Header{Name: n, Mode: mode, Size: int64(len(files[n])), ModTime: when, Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if err := t.WriteHeader(h); err != nil {
			return "", err
		}
		if _, err := t.Write(files[n]); err != nil {
			return "", err
		}
	}
	if err := errors.Join(t.Close(), z.Close()); err != nil {
		return "", err
	}
	name := fmt.Sprintf("skein_%s_%s.tar.gz", version, target)
	return name, os.WriteFile(filepath.Join(out, name), buf.Bytes(), 0o644) //nolint:gosec // a release asset
}

// releaseFiles is what one target's archive carries, by name: both programs from dir, a Linux
// skein-engine refused unless it is static, and the docs from the tree at root.
func releaseFiles(root, dir, target string) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, p := range releasePrograms() {
		b, err := os.ReadFile(filepath.Join(dir, p)) //nolint:gosec // a program the release's build made, by the workflow's path
		if err != nil {
			return nil, fmt.Errorf("no %s built for it: %w", p, err)
		}
		if len(b) == 0 {
			return nil, fmt.Errorf("no %s built for it: the file is empty", p)
		}
		files[p] = b
	}
	if strings.HasPrefix(target, "linux_") {
		if why := notStatic(files[kernelspec.EngineProgram]); why != "" {
			return nil, fmt.Errorf("its skein-engine is not statically linked: %s", why)
		}
	}
	for _, d := range releaseDocs() {
		b, err := os.ReadFile(filepath.Join(root, d)) //nolint:gosec // a file of the release's own tree
		if err != nil {
			return nil, fmt.Errorf("%s is missing: %w", d, err)
		}
		if len(b) == 0 {
			return nil, fmt.Errorf("%s is empty", d)
		}
		files[d] = b
	}
	return files, nil
}

// notStatic is why the ELF program in b is not statically linked: it is not ELF, names an
// interpreter, or needs a shared library; "" when it is static.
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

// releaseChecksums writes out/checksums.txt: the sha256 of each archive and package in out, one
// "<sha256>  <name>" line each, in name order, as GoReleaser wrote it. It refuses an out that does
// not hold the four archives and the four packages.
func releaseChecksums(out string, o, e *lines) int {
	var names []string
	err := filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error { //nolint:gosec // the release's own folder, by the workflow's path
		if err != nil || d.IsDir() && path != out {
			if err == nil {
				return filepath.SkipDir
			}
			return err
		}
		n := d.Name()
		if strings.HasSuffix(n, ".tar.gz") || strings.HasSuffix(n, ".deb") || strings.HasSuffix(n, ".rpm") {
			names = append(names, n)
		}
		return nil
	})
	if err == nil && len(names) != 8 {
		err = fmt.Errorf("%s holds %d archives and packages, want 8: %v", out, len(names), names)
	}
	var b strings.Builder
	for _, n := range names {
		if err != nil {
			break
		}
		var data []byte
		if data, err = os.ReadFile(filepath.Join(out, n)); err == nil { //nolint:gosec // an asset in the release's own folder
			sum := sha256.Sum256(data)
			b.WriteString(hex.EncodeToString(sum[:]) + "  " + n + "\n")
		}
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(out, "checksums.txt"), []byte(b.String()), 0o644) //nolint:gosec // a release asset
	}
	if err != nil {
		e.f("checksums: %v\n", err)
		return 1
	}
	o.f("checksums: %d files in %s\n", len(names), filepath.Join(out, "checksums.txt"))
	return 0
}
