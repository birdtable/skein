package acceptance

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// engineProgram is skein-engine as it is built, once for the package.
var engineProgram = testkit.Build("cmd/skein-engine") //nolint:gochecknoglobals // one build per process

// besideOnce links skein-engine beside the skein clitest runs, once for the
// package, and besideErr is why it could not.
var (
	besideOnce sync.Once //nolint:gochecknoglobals // one link per process, as the builds are
	besideErr  error     //nolint:gochecknoglobals // besideOnce's outcome
)

// engineBesideSkein puts skein-engine beside the skein t's runs start, as a
// release lays the two out: a watch's up writes the Engine's unit to run
// it from there, and refuses where it is not. A hard link in testkit's own
// folder, as clitest's skein is, so its restore removes it too.
func engineBesideSkein(t *testing.T, env map[string]string) {
	t.Helper()
	pageOfItsOwn(t.Context(), t, env)
	skein := clitest.Binary(t)
	besideOnce.Do(func() {
		p := engineProgram.Path()
		if p == "" {
			besideErr = errors.New(engineProgram.Run().Stderr)
			return
		}
		besideErr = os.Link(p, engine.Beside(skein))
	})
	if besideErr != nil {
		t.Fatalf("could not put skein-engine beside skein: %v", besideErr)
	}
}

// viewAddrLine is machine.toml's view_addr, where a test already set it.
var viewAddrLine = regexp.MustCompile(`(?m)^view_addr = "([^"]+)"$`)

// pageOfItsOwn gives the Engine a test starts under env a loopback port
// of its own for Skein Web, machine.toml's view_addr, put first in the
// file so no table holds it, and gives that address: the one already
// there where a test set it. Without it every Engine a test starts would
// serve the page on this machine's 127.0.0.1:7420, or wait on the view
// a person runs there.
func pageOfItsOwn(ctx context.Context, t *testing.T, env map[string]string) string {
	t.Helper()
	conf := env["XDG_CONFIG_HOME"]
	if conf == "" {
		t.Fatal("the test's environment names no XDG_CONFIG_HOME, where machine.toml gives Skein Web its port")
	}
	file := filepath.Join(conf, "skein", "machine.toml")
	was, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if m := viewAddrLine.FindSubmatch(was); m != nil {
		return string(m[1])
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Join([]string{`view_addr = "` + addr + `"`, string(was)}, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	return addr
}
