//go:build ignore

// gtaselect is gta's command with one difference: it loads the module's own packages and what
// they import, where the command loads every package of every module in the graph, with its
// tests, and fetches them all first. The selection is the same: only a package of this module
// is ever listed, and no module we require imports one back (TestNoRequiredModuleRequiresSkein).
// task select builds it with tools/gta.mod.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/digitalocean/gta"
)

func main() {
	log.SetFlags(0)
	module := flag.String("module", "", "the module whose packages are listed")
	changed := flag.String("changed-files", "", "a file of absolute paths, one a line")
	flag.Parse()

	b, err := os.ReadFile(*changed)
	if err != nil {
		log.Fatal(err)
	}
	var files []string
	for line := range strings.Lines(string(b)) {
		if f := strings.TrimSpace(line); f != "" {
			files = append(files, f)
		}
	}
	prefix := *module + "/"
	g, err := gta.New(gta.SetPrefixes(prefix), gta.SetDiffer(gta.NewFileDiffer(files)),
		gta.SetPackager(gta.NewPackager([]string{prefix}, nil)))
	if err != nil {
		log.Fatalf("gtaselect: %v", err)
	}
	pkgs, err := g.ChangedPackages()
	if err != nil {
		log.Fatalf("gtaselect: %v", err)
	}
	for _, p := range pkgs.AllChanges {
		if p.Dir != "" {
			fmt.Println(p.ImportPath)
		}
	}
}
