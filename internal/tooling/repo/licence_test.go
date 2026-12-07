package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// apacheText is the SHA-256 of the Apache License 2.0's text as apache.org
// gives it, its appendix's copyright line unfilled (#3438).
const apacheText = "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"

// packageSource is the gate helper's file that writes the release's archives (gate package): the
// files each archive carries are what its releaseDocs and releasePrograms return.
const packageSource = "internal/tooling/gate/package.go"

// archiveList is releaseDocs' or releasePrograms' list in packageSource's text.
var archiveList = regexp.MustCompile(`(?s)func (?:releaseDocs|releasePrograms)\(\) \[\]string \{\s*return \[\]string\{([^}]*)\}`)

// archiveFiles is the files every release archive carries, the docs and then the programs, from
// the text of packageSource.
func archiveFiles(src []byte) []string {
	var files []string
	for _, m := range archiveList.FindAllSubmatch(src, -1) {
		// a name is written out, or it is the engine's, which package.go takes from spec
		for _, q := range regexp.MustCompile(`"([^"]+)"|\bkernelspec\.EngineProgram\b`).FindAllSubmatch(m[1], -1) {
			if q[1] == nil {
				files = append(files, spec.EngineProgram)
				continue
			}
			files = append(files, string(q[1]))
		}
	}
	return files
}

// holderLine is a filled copyright line, which LICENSE's appendix and NOTICE
// share (#3568). No test spells the holder: R7 keeps the name to those files.
var holderLine = regexp.MustCompile(`(?m)^( *)(Copyright \d{4} .+)$`)

// holderFaults is what is wrong with the holder LICENSE and NOTICE name.
func holderFaults(licence, notice []byte) []string {
	l, n := holderLine.FindSubmatch(licence), holderLine.FindSubmatch(notice)
	if l == nil || n == nil || string(l[2]) != string(n[2]) {
		return []string{"LICENSE and NOTICE do not name the same copyright holder"}
	}
	return nil
}

// licenceFaults is what is wrong with a LICENSE and the archives gate package writes.
func licenceFaults(licence, pkg []byte) []string {
	var out []string
	unfilled := holderLine.ReplaceAll(licence, []byte("${1}Copyright [yyyy] [name of copyright owner]"))
	if sum := sha256.Sum256(unfilled); hex.EncodeToString(sum[:]) != apacheText {
		out = append(out, "LICENSE is not the Apache-2.0 text, unchanged")
	}
	files := archiveFiles(pkg)
	if len(files) == 0 {
		return append(out, packageSource+" lists no files for the archives")
	}
	for _, want := range []string{"LICENSE", "NOTICE"} {
		if !slices.Contains(files, want) {
			out = append(out, "the release's archives (gate package) do not carry "+want)
		}
	}
	return out
}

// #3438: skein is Apache-2.0, and every archive carries the licence and the
// notice. The plants: the MIT text back in LICENSE, and NOTICE out of the
// archive's files.
//
// What it costs when this fails: an archive goes out with no licence in it,
// or under one that is not the project's.
func TestSkeinIsApacheAndEveryArchiveCarriesTheLicenceAndTheNotice(t *testing.T) {
	t.Parallel()
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	licence, pkg := read("LICENSE"), read(packageSource)
	if faults := licenceFaults(licence, pkg); len(faults) > 0 {
		t.Errorf("%s", strings.Join(faults, "\n"))
	}
	notice := read("NOTICE")
	if faults := holderFaults(licence, notice); len(faults) > 0 {
		t.Errorf("%s", strings.Join(faults, "\n"))
	}
	if f := holderFaults(licence, []byte("skein\nCopyright 2026 another holder\n")); len(f) != 1 {
		t.Errorf("a NOTICE naming another holder passed: %v", f)
	}
	mit := []byte("MIT License\n\nPermission is hereby granted, free of charge, to any person obtaining a copy\n")
	if f := licenceFaults(mit, pkg); len(f) != 1 || !strings.Contains(f[0], "Apache-2.0") {
		t.Errorf("the MIT text passed: %v", f)
	}
	noNotice := strings.Replace(string(pkg), `"NOTICE", `, "", 1)
	if noNotice == string(pkg) {
		t.Fatal("the plant took nothing out: the archive's files are not written as this test expects")
	}
	if f := licenceFaults(licence, []byte(noNotice)); len(f) != 1 || !strings.Contains(f[0], "NOTICE") {
		t.Errorf("an archive without NOTICE passed: %v", f)
	}
}
