// Command table prints the register as one table, read from its rows
// (make register).
package main

import (
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/tooling/register"
)

func main() {
	dir := "docs/register"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	rows, err := register.Read(dir)
	if err == nil {
		err = register.Table(os.Stdout, rows)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
