package isolate

import (
	"os"
	"os/exec"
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

// Program is WriteProgram for a program this account alone runs, so a test
// that copies one names no mode.
func Program(t testing.TB, path string, body []byte) {
	t.Helper()
	WriteProgram(t, path, body, os.FileMode(0o700))
}

// Script writes body to path, where nothing is yet, as a shell script this account
// can run, through Program. Its first line names the sh PATH finds, so a test
// writes no system's path to a shell and no mode.
func Script(t testing.TB, path, body string) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	Program(t, path, []byte("#!"+sh+"\n"+body))
}
