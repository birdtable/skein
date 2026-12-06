// Command claude is the claude stand-in as a program of its own, for what has
// no test to place one with: a TestMain, the browser journeys and
// scripts/firstcall (#3561). A test places standin's through standin.Place.
package main

import (
	"os"

	"github.com/birdtable/skein/internal/tooling/standin"
)

func main() { os.Exit(standin.Claude(os.Args[1:])) } //nolint:forbidigo // go.errors.4: a stand-in's main ends with the code it answers
