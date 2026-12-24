package isolate

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// WriteProgram writes body to path, where nothing is yet, as a program a test
// runs, with mode, through go-testkit's WriteProgram: no process of this one is
// forked between the file's open and its close, so a parallel test's fork never
// makes its exec fail with "text file busy" (golang/go#22315). It is the one way
// a test writes a file it then runs.
func WriteProgram(t testing.TB, path string, body []byte, mode os.FileMode) {
	t.Helper()
	if err := testkit.WriteProgram(path, body, mode); err != nil {
		t.Fatal(err)
	}
}
