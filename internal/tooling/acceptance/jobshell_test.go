package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Through the binary: a command that is a function of the caller's shell,
// defined in the file an interactive sh reads first ($ENV), runs under a
// job with shell = true and under --shell, each word as given, and says it
// ran through the shell; under a job without either, the function is not
// found, as before.
//
// What it costs when this fails: an npm that the caller's ~/.zshrc gives a
// registry's token runs under skein job without it, and a gate that installs
// a private package gets 401 only when skein holds its slot.
func TestAJobWithShellRunsTheCallersShellFunctions(t *testing.T) {
	t.Parallel()
	_, env, _ := grown(t)
	mt := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, enginetest.Machine("[jobs.build]\nslots = 1\nshell = true\n\n[jobs.plain]\nslots = 1\n"), 0o600)
	rc := filepath.Join(isolate.TempDir(t), "rc")
	_ = os.WriteFile(rc, []byte("greet() { printf 'fn:%s|' \"$@\"; echo; }\n"), 0o600)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	caller := asCaller(env, "builder-2")
	caller["SHELL"], caller["ENV"] = sh, rc
	for _, args := range [][]string{{"job", "build", "--"}, {"job", "plain", "--shell", "--"}} {
		r := clitest.RunIn(t, isolate.TempDir(t), caller, append(args, "greet", "a b", "$(nope)")...)
		if r.Code != 0 || !strings.Contains(r.Stdout, "fn:a b|fn:$(nope)|") || !strings.Contains(r.Stderr, "runs through "+sh+" -i +m") {
			t.Errorf("skein %s greet: exit %d\nstdout:\n%s\nstderr:\n%s", strings.Join(args, " "), r.Code, r.Stdout, r.Stderr)
		}
	}
	plain := clitest.RunIn(t, isolate.TempDir(t), caller, "job", "plain", "--", "greet", "x")
	if plain.Code == 0 || strings.Contains(plain.Stdout, "fn:") || strings.Contains(plain.Stderr, "runs through") {
		t.Errorf("a job without shell ran the caller's function: exit %d\nstdout:\n%s\nstderr:\n%s", plain.Code, plain.Stdout, plain.Stderr)
	}
	caller["SHELL"] = "/box/bin/fish"
	if r := clitest.RunIn(t, isolate.TempDir(t), caller, "job", "build", "--", "greet"); r.Code == 0 || !strings.Contains(r.Stderr, "like sh") {
		t.Errorf("a job with shell under fish: exit %d\nstderr:\n%s", r.Code, r.Stderr)
	}
}
