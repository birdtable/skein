// Command ddl writes the record schema's DDL, each dialect, to its golden
// files (ddl.Goldens under ddl.GoldenDir), run from the repository's root
// by task schema-ddl. With -check it renders in memory, compares with the
// committed files and writes nothing, exiting 1 with each stale file and
// its first differing line: the gate's goldens-check runs that.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/schema/ddl"
)

func main() {
	check := flag.Bool("check", false, "compare the golden files with what the code renders, and write nothing")
	flag.Parse()
	dir := filepath.FromSlash(ddl.GoldenDir)
	if *check {
		if err := ddl.Check(os.DirFS(dir)); err != nil {
			fmt.Fprintln(os.Stderr, "ddl:", err)
			os.Exit(1)
		}
		fmt.Println("ddl: the golden files in", dir, "are what the code renders")
		return
	}
	if err := write(dir); err != nil {
		fmt.Fprintln(os.Stderr, "ddl:", err)
		os.Exit(1)
	}
}

// write puts Goldens in dir, made where it is missing.
func write(dir string) error {
	files, err := ddl.Goldens()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		// The schema module takes the standard library and go-sql only
		// (schema/record's TestNoImports), so go-files' write is out of its
		// reach; a golden is a test file the generator replaces whole.
		if err := os.WriteFile(filepath.Join(dir, name), []byte(files[name]), 0o600); err != nil { //nolint:forbidigo // above
			return err
		}
	}
	fmt.Println("ddl: wrote", strings.Join(names, " and "), "in", dir)
	return nil
}
