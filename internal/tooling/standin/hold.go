package standin

import (
	"os"
	"strconv"
	"time"
)

// holdBound is the longest a hold on a folder runs, longer than any test: a
// test killed before its cleanup never removes the folder, and the hold is
// detached, so nothing else ends it. The longest is the silent budget's, whose
// agents stay at their prompt through its setup and a ten-minute window.
var holdBound = 30 * time.Minute //nolint:gochecknoglobals // test seam: the bound's test shortens it

// SessionHold is whether argv is the process of a stand-in's session (begin):
// a hold on a folder. It runs on when the program that started it ends, as a
// session on a real host does.
func SessionHold(argv []string) bool {
	if len(argv) != 3 || argv[1] != holdArg {
		return false
	}
	_, err := strconv.Atoi(argv[2])
	return err != nil // a number is the seconds of a child left behind
}

// hold is a stand-in started to be left running. Its second argument is
// the seconds it sleeps before it ends, or a session's folder, while which
// is there it runs, holdBound at most.
func hold(_ sys, args []string) (int, bool) {
	n, what := 30, ""
	if len(args) > 1 {
		what = args[1]
	}
	if v, err := strconv.Atoi(what); err == nil {
		n = v
	} else if what != "" {
		for end := time.Now().Add(holdBound); exists(what) && time.Now().Before(end); {
			time.Sleep(100 * time.Millisecond)
		}
		return 0, true
	}
	time.Sleep(time.Duration(n) * time.Second)
	return 0, true
}

// leave starts this stand-in again as a hold of secs seconds on the same
// stdout, and does not wait for it: the child a program leaves behind,
// holding the stream its reader waits on.
func leave(s sys, secs int) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	p, err := os.StartProcess(self, []string{self, holdArg, strconv.Itoa(secs)}, &os.ProcAttr{ //nolint:forbidigo // cli.process.1: the stand-in starts only itself, as the program's child, never a program skein runs
		Env:   s.environ,
		Files: []*os.File{nil, s.stdout, nil},
	})
	if err != nil {
		return err
	}
	return p.Release()
}
