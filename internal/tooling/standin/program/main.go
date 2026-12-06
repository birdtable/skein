// Command program is skein's stand-in program (A-48, #3561): fake.Main with
// standin's handlers. Tests place it through standin.Place, never by hand.
package main

import (
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/tooling/standin"
)

func main() { fake.Main(standin.Handlers()) }
