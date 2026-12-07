package acceptance

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/surfaces/view/web"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// hookBudget is the SessionStart brief's timeout in the plugin's hooks
// (internal/hook, timeoutBrief): a hook past it is one Claude kills.
const hookBudget = 10 * time.Second

// The install smoke (#3464): skein as a user gets it, unpacked from the
// release archive SKEIN_SMOKE_ARCHIVE names (task release-snapshot builds
// one), runs version, init, check, a dry-run plan and the SessionStart hook
// from its fixture in a home of its own, each to done, the hook within its
// budget, and serves the view's page (B-719). It starts no agent and no
// launcher. The archive holds no hook binary of its own (#2744), so the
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
		{"init", time.Minute, "", []string{"init", "--apply"}},
		{"check", time.Minute, "", []string{"check"}},
		{"plan", time.Minute, "", []string{"plan"}},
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
	if err := servesItsPage(t, bin, project); err != nil {
		return fmt.Errorf("step page: %w", err)
	}
	return nil
}

// servesItsPage runs the archive's Skein Web (skein engine web) in project on a free loopback port, and is nil
// when / answers 200 with the page (B-719): v0.2.3's archives were built without it, and their
// view answered 404, "this skein was built without its page".
func servesItsPage(t *testing.T, bin, project string) error {
	t.Helper()
	addr := freeAddr(t)
	p := clitest.StartBinary(t, bin, project, "engine", "web", "--addr", addr) // Skein Web, as the Engine serves it
	defer p.Stop()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) { //nolint:forbidigo // sleep-polls: a real child's port, which signals nothing
		resp, err := http.Get("http://" + addr + "/") //nolint:noctx // the archive's binary, on loopback
		if err != nil {
			if time.Now().After(end) {
				return fmt.Errorf("the view did not answer on %s within 30s: %w\n%s", addr, err, p.Out())
			}
			continue
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(strings.ToLower(string(b)), "<!doctype html") {
			return fmt.Errorf("GET / answered %d, not the page:\n%s\n%s", resp.StatusCode, b, p.Out())
		}
		return nil
	}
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
	for _, name := range []string{"skein", "skein.exe"} {
		bin := filepath.Join(dir, name)
		if _, err := os.Stat(bin); err == nil {
			return bin, nil
		}
	}
	return "", errors.New("the archive holds no skein")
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
		if h.Typeflag == tar.TypeReg {
			if err := place(dir, h.Name, os.FileMode(h.Mode).Perm(), tr); err != nil {
				return err
			}
		}
	}
}

// place writes one of the archive's files under dir. The release's files
// are at its root, so one in a folder is not skein's and is left out.
func place(dir, name string, mode os.FileMode, r io.Reader) error {
	if name != filepath.Base(name) {
		return nil
	}
	out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(r, 1<<30))
	return errors.Join(err, out.Close())
}

// The install smoke's planted reds (#3464): an archive whose skein is cut
// short fails at version, one whose skein has no hook command fails at the
// hook, and one whose skein was built without its page fails at the page,
// each by its step's name. clitest's build carries whatever the clone's
// internal/surfaces/view/web/dist holds: only the placeholder in a fresh clone, an
// earlier task embed's page in another, read here by the rule the binary
// reads it by (web.HasPage). That build stands for whichever of the whole
// skein and the one with no page it really is, and the other is built with
// a page of the test's own or with none (built): one link more, never two,
// and neither a stand-in.
//
// What it costs when this fails: the smoke passes an archive no user can
// run, or names a step that is not the one that broke.
func TestTheInstallSmokeNamesTheStepThatBroke(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" { //nolint:forbidigo // the hook's red is a shell script, which Windows does not run (#3458)
		//nolint:forbidigo // as above: no shell to run the planted red on Windows
		t.Skip("SKIPPED: the planted reds pack a tar.gz and a shell script")
	}
	whole, err := os.ReadFile(clitest.Binary(t))
	if err != nil {
		t.Fatal(err)
	}
	carried := web.HasPage(os.DirFS(dist(t)))
	skein := func(t *testing.T, page bool) []byte {
		t.Helper()
		if page == carried {
			return whole
		}
		return built(t, page)
	}
	t.Run("the whole skein passes", func(t *testing.T) {
		t.Parallel()
		if err := smoke(t, pack(t, skein(t, true))); err != nil {
			t.Errorf("the smoke over the whole skein: %v", err)
		}
	})
	t.Run("a skein built without its page fails at the page", func(t *testing.T) {
		t.Parallel()
		err := smoke(t, pack(t, skein(t, false)))
		if err == nil || !strings.HasPrefix(err.Error(), "step page:") || !strings.Contains(err.Error(), "built without its page") {
			t.Errorf("the smoke over a skein with no page: %v", err)
		}
	})
	t.Run("a truncated skein fails at version", func(t *testing.T) {
		t.Parallel()
		err := smoke(t, pack(t, whole[:len(whole)/2]))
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
		wrapper := "#!/bin/sh\nif [ \"$1\" = hook ]; then echo 'unknown command \"hook\" for \"skein\"' >&2; exit 64; fi\nexec '" + inner + "' \"$@\"\n"
		err := smoke(t, pack(t, []byte(wrapper)))
		if err == nil || !strings.HasPrefix(err.Error(), "step hook:") {
			t.Errorf("the smoke over a skein with no hook: %v", err)
		}
	})
}

// built is skein built from this tree, carrying a page of the test's own,
// or with page false none, and nothing of what the clone's
// internal/surfaces/view/web/dist holds but its placeholder. The page goes in through
// go build's -overlay, as task build hands the real one to go build (B-719);
// with page false the overlay takes every other file there out.
func built(t *testing.T, page bool) []byte {
	t.Helper()
	dist, root := dist(t), repoRoot(t)
	replace := map[string]string{}
	if page {
		for _, name := range []string{"index.html", "project.html"} {
			p := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(p, []byte("<!doctype html>\n<title>the smoke's page</title>\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			replace[filepath.Join(dist, name)] = p
		}
	}
	err := filepath.WalkDir(dist, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == filepath.Join(dist, "placeholder.txt") {
			return err
		}
		if _, planted := replace[p]; !planted {
			replace[p] = "" // an empty replacement is a file go build reads as gone
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// go matches the keys against the folder as it reads its working directory, which may be
	// the clone's path with its links resolved (/tmp is /private/tmp on a Mac), so name both.
	if resolved, err := filepath.EvalSymlinks(dist); err == nil && resolved != dist {
		for k, v := range replace {
			if rel, err := filepath.Rel(dist, k); err == nil {
				replace[filepath.Join(resolved, rel)] = v
			}
		}
	}
	b, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(t.TempDir(), "page.overlay.json")
	if err := os.WriteFile(overlay, b, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "skein")
	c := exec.CommandContext(t.Context(), "go", "build", "-overlay", overlay, "-o", bin, "./cmd/skein") //nolint:gosec // go, building this tree with paths made here
	c.Dir, c.Env = root, testkit.Clean(os.Environ())
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("go build with the overlay: %v\n%s", err, out)
	}
	body, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// dist is the folder of this tree the binary embeds its page from.
func dist(t *testing.T) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "internal", "surfaces", "view", "web", "dist")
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

// pack is a .tar.gz in t's temp folder that holds skein, with body.
func pack(t *testing.T, body []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "skein.tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "skein", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), gz.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return p
}
