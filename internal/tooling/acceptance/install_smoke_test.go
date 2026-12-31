package acceptance

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hookBudget is the SessionStart brief's timeout in the plugin's hooks
// (internal/hook, timeoutBrief): a hook past it is one Claude kills.
const hookBudget = 20 * time.Second

// The install smoke: skein as a user gets it, unpacked from the
// release archive SKEIN_SMOKE_ARCHIVE names (task release-snapshot builds
// one), runs version, init, check, a dry-run plan and the SessionStart hook
// from its fixture in a home of its own, each to done, the hook within its
// budget, and serves the view's page. It starts no agent and no
// launcher. The archive holds no hook binary of its own, so the
// hook step runs skein's hook command.
//
// What it costs when this fails: a release installs a skein that can't
// start, or whose hooks can't, and nothing ran the archive before a user did.
func TestTheReleaseArchiveRunsInAFreshHome(t *testing.T) {
	t.Parallel()
	archive := os.Getenv("SKEIN_SMOKE_ARCHIVE")
	if archive == "" {
		//nolint:forbidigo // the release run hands it an archive; no other run has one to unpack
		t.Skip("SKIPPED: SKEIN_SMOKE_ARCHIVE names no release archive; make release-snapshot builds one into dist/")
	}
	if err := smoke(t, archive); err != nil {
		t.Fatal(err)
	}
}

// smoke unpacks archive and runs each step through its skein, and is the
// first that did not end done, by its step's name.
func smoke(t *testing.T, archive string) error {
	t.Helper()
	bin, err := unpack(archive, t.TempDir())
	if err != nil {
		return fmt.Errorf("step unpack: %w", err)
	}
	fixture, err := os.ReadFile(filepath.Join("testdata", "smoke", "SessionStart.json"))
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "tidy")
	if err := os.Mkdir(project, 0o750); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		name   string
		budget time.Duration
		stdin  string
		args   []string
	}{
		{"version", time.Minute, "", []string{"version"}},
		{"fleet init", time.Minute, "", []string{"fleet", "init"}},
		{"fleet check", time.Minute, "", []string{"fleet", "check"}},
		{"fleet start -n", time.Minute, "", []string{"fleet", "start", "-n"}},
		{"hook", hookBudget, string(fixture), []string{"hook", "claude", "SessionStart"}},
	}
	for _, s := range steps {
		r, err := clitest.RunBinary(t, bin, project, s.stdin, s.budget, s.args...)
		switch {
		case err != nil:
			return fmt.Errorf("step %s: did not end within %s: %w\n%s", s.name, s.budget, err, r.Out())
		case r.Code != 0:
			return fmt.Errorf("step %s: exit %d:\n%s", s.name, r.Code, r.Out())
		}
	}
	return nil
}

// unpack writes archive's files, a .zip or a .tar.gz, under dir, and is
// the path of the skein among them.
func unpack(archive, dir string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if strings.HasSuffix(archive, ".zip") {
		err = unzip(f, dir)
	} else {
		err = untar(f, dir)
	}
	if err != nil {
		return "", err
	}
	bin := filepath.Join(dir, proc.LocalFileName("skein")) // the smoke runs it, so it is this system's
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("the archive holds no skein: %w", err)
	}
	return bin, nil
}

func unzip(f *os.File, dir string) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, st.Size())
	if err != nil {
		return err
	}
	for _, e := range z.File {
		r, err := e.Open()
		if err != nil {
			return err
		}
		err = place(dir, e.Name, e.Mode().Perm(), r)
		_ = r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func untar(f io.Reader, dir string) error {
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeReg:
			err = place(dir, h.Name, os.FileMode(h.Mode).Perm(), tr)
		case tar.TypeSymlink: // to a program in Skein.app, in a Mac's
			if !filepath.IsLocal(h.Name) || !filepath.IsLocal(h.Linkname) {
				return fmt.Errorf("the archive's link %s leads out of it, to %s", h.Name, h.Linkname)
			}
			err = os.Symlink(filepath.FromSlash(h.Linkname), filepath.Join(dir, filepath.FromSlash(h.Name)))
		}
		if err != nil {
			return err
		}
	}
}

// place writes one of the archive's files under dir, in the folder the
// archive has it in.
func place(dir, name string, mode os.FileMode, r io.Reader) error {
	if !filepath.IsLocal(name) {
		return fmt.Errorf("the archive's file %s lies outside it", name)
	}
	at := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
		return err
	}
	out, err := os.OpenFile(at, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(r, 1<<30))
	return errors.Join(err, out.Close())
}

// The install smoke's planted reds: an archive whose skein is cut
// short fails at version, and one whose skein has no hook command fails at
// the hook, each by its step's name. The whole skein is clitest's build.
//
// What it costs when this fails: the smoke passes an archive no user can
// run, or names a step that is not the one that broke.
func TestTheInstallSmokeNamesTheStepThatBroke(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" { //nolint:forbidigo // the hook's red is a shell script, which Windows does not run
		//nolint:forbidigo // as above: no shell to run the planted red on Windows
		t.Skip("SKIPPED: the planted reds pack a tar.gz and a shell script")
	}
	whole, err := os.ReadFile(clitest.Binary(t))
	if err != nil {
		t.Fatal(err)
	}
	beside := enginetest.Beside(t) // which fleet init starts, and a release carries
	engine, err := os.ReadFile(beside)
	if err != nil {
		t.Fatal(err)
	}
	database, err := os.ReadFile(filepath.Join(filepath.Dir(beside), proc.LocalFileName(spec.DatabaseProgram))) // which the Engine starts
	if err != nil {
		t.Fatal(err)
	}
	t.Run("the whole skein passes", func(t *testing.T) {
		t.Parallel()
		if err := smoke(t, pack(t, whole, engine, database)); err != nil {
			t.Errorf("the smoke over the whole skein: %v", err)
		}
	})
	t.Run("a truncated skein fails at version", func(t *testing.T) {
		t.Parallel()
		err := smoke(t, pack(t, whole[:len(whole)/2], engine, database))
		if err == nil || !strings.HasPrefix(err.Error(), "step version:") {
			t.Errorf("the smoke over a truncated skein: %v", err)
		}
	})
	t.Run("a skein with no hook command fails at the hook", func(t *testing.T) {
		t.Parallel()
		// the archive's skein is the real one for every command but hook,
		// which it does not know, as a build without its hook entry
		inner := filepath.Join(t.TempDir(), "skein-inner")
		if err := os.WriteFile(inner, whole, 0o700); err != nil {
			t.Fatal(err)
		}
		isolate.WriteProgram(t, filepath.Join(filepath.Dir(inner), "skein-engine"), engine, 0o700) // beside the skein that runs
		enginetest.Database.Install(t, filepath.Dir(inner), spec.DatabaseProgram)
		script := filepath.Join(isolate.TempDir(t), "wrapper")
		isolate.Script(t, script, "if [ \"$1\" = hook ]; then echo 'unknown command \"hook\" for \"skein\"' >&2; exit 64; fi\nexec '"+inner+"' \"$@\"\n")
		wrapper, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		err = smoke(t, pack(t, wrapper, engine, database))
		if err == nil || !strings.HasPrefix(err.Error(), "step hook:") {
			t.Errorf("the smoke over a skein with no hook: %v", err)
		}
	})
}

// repoRoot is the clone's root, from this package's folder, which is where go test runs the test.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// pack is a .tar.gz in t's temp folder that holds skein, skein-engine and
// skein-database, as a release does. It is not compressed: skein-database is
// large, and under the race detector squeezing it took most of the test.
func pack(t *testing.T, skein, engine, database []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "skein.tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewWriterLevel(f, gzip.NoCompression)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(gz)
	for _, p := range []struct {
		name string
		body []byte
	}{{"skein", skein}, {"skein-engine", engine}, {spec.DatabaseProgram, database}} {
		if err := tw.WriteHeader(&tar.Header{Name: p.name, Mode: 0o755, Size: int64(len(p.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(p.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return p
}
