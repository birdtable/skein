package machine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/filestest"
	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-files/trust/trusttest"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// put writes body to name in dir, at mode, whatever the umask.
func put(t *testing.T, dir, name, body string, mode fs.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// groupOf is the owning group of the file at p, read on its handle. Where
// the system gives a file no group (Windows), the mode bits these tests set
// judge nothing, and the test is skipped.
func groupOf(t *testing.T, p string) uint32 {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gid, ok, err := trust.GroupOf(f)
	if err != nil {
		t.Fatalf("the group of %s: %v", p, err)
	}
	if !ok {
		t.Skipf("%s: this system gives a file no owning group, so its mode bits judge nothing", p) //nolint:forbidigo // tests.admission.5: Windows gives a file no owning group, so there is nothing to judge
	}
	return gid
}

// A roster in a folder another account can write is refused with
// what was seen and the command that fixes it, and nothing of it is read.
//
// What it costs when this fails: another account on the machine drops its
// own skein.toml in, and skein runs its commands with the operator's rights.
func TestATrustedReadRefusesAFolderOthersCanWrite(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "acme")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := put(t, dir, "skein.toml", "[project]\n", os.FileMode(0o644))
	groupOf(t, p)
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	b, err := ReadTrusted(p, 1<<20)
	if _, ok := errors.AsType[*Untrusted](err); !ok {
		t.Fatalf("read %q, err %v: want an *Untrusted", b, err)
	}
	if !errors.Is(err, trust.ErrOthersWrite) || !strings.Contains(err.Error(), "chmod") || !strings.Contains(err.Error(), dir) {
		t.Errorf("the refusal does not name the folder and its fix: %v", err)
	}
}

// A 0664 roster in a 0775 folder passes where its group is this
// account's alone, and the same modes with a group not admitted are refused.
//
// What it costs when this fails: every roster in a git checkout on a host
// with a private group and umask 002 is refused, or a shared group's member
// writes the roster.
func TestATrustedReadAdmitsOnlyTheAccountsOwnGroup(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "acme")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := put(t, dir, "skein.toml", "[project]\n", os.FileMode(0o664))
	if err := os.Chmod(dir, 0o775); err != nil {
		t.Fatal(err)
	}
	gid := groupOf(t, p)
	own := trust.Who{Group: func(g uint32) bool { return g == gid }}
	if b, err := readTrusted(p, 1<<20, own); err != nil || string(b) != "[project]\n" {
		t.Errorf("a group of the account's own: %q, %v", b, err)
	}
	var u *Untrusted
	if _, err := readTrusted(p, 1<<20, trust.Who{}); !errors.As(err, &u) {
		t.Errorf("a group not admitted was read: %v", err)
	}
}

// One load over many files looks up whom they may belong to once, and still
// judges each file at its own read: one made writable by others after the
// first read is refused. The next load looks again, so an account whose
// group is no longer its alone is refused what the last load read.
//
// What it costs when this fails: the lookup runs again for every config
// file, a third of a quiet fleet's Engine; or, held too long, a group given
// a second member still writes the roster skein runs on.
func TestALoadLooksTheGroupUpOnceAndJudgesEachFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, name := range []string{"skein.toml", "hub.toml", "builder.toml", "machine.toml"} {
		files = append(files, put(t, dir, name, "x = 1\n", os.FileMode(0o664)))
	}
	gid := groupOf(t, files[0])
	lookups, alone := 0, true
	load := func() TrustedLoad {
		return loadTrusting(func() trust.Who {
			return trustingWith(func(context.Context) (uint32, bool, error) { lookups++; return gid, alone, nil }, noHome)
		})
	}
	first := load()
	for _, p := range files {
		if _, err := first.Read(p, 1<<20); err != nil {
			t.Errorf("%s, its group this account's own: %v", p, err)
		}
	}
	if lookups != 1 {
		t.Errorf("a load of %d files looked the group up %d times, want once", len(files), lookups)
	}
	if err := os.Chmod(files[1], 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Read(files[1], 1<<20); !errors.Is(err, trust.ErrOthersWrite) {
		t.Errorf("a file others can write since the load's first read: %v, want it refused", err)
	}
	alone = false
	if _, err := load().Read(files[0], 1<<20); !errors.Is(err, trust.ErrOthersWrite) || lookups != 2 {
		t.Errorf("the next load, the group no longer the account's alone: %v after %d lookups, want it refused after 2", err, lookups)
	}
}

// Judge refuses what Read refuses, in its words, and reads nothing: a file
// others can write, a folder above it others can write, a group no longer
// this account's alone, a file that no longer opens and one that is gone.
//
// What it costs when this fails: a caller that judges the files of a config
// it keeps goes on with one a load would refuse.
func TestAJudgeRefusesWhatAReadRefuses(t *testing.T) { //nolint:paralleltest // serial: each case changes the one file and puts it back
	above := filepath.Join(isolate.TempDir(t), "acme")
	dir := filepath.Join(above, "roster")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := put(t, dir, "skein.toml", "x = 1\n", os.FileMode(0o664))
	gid := groupOf(t, p)
	alone := true
	open := func(name string) func(*testing.T) {
		return func(t *testing.T) { t.Helper(); trusttest.Loosen(t, name, trusttest.OthersWrite) }
	}
	for _, c := range []struct { //nolint:paralleltest // serial, as the test is
		what   string
		change func(*testing.T) // put back at its subtest's end
		want   error
	}{
		{"nothing changed", func(*testing.T) {}, nil},
		{"the file others can write", open(p), trust.ErrOthersWrite},
		{"its folder others can write", open(dir), trust.ErrOthersWrite},
		{"the folder above others can write", open(above), trust.ErrOthersWrite},
		{"a group with a second member", func(t *testing.T) {
			t.Helper()
			alone = false
			t.Cleanup(func() { alone = true })
		}, trust.ErrOthersWrite},
		{"a file that does not open", func(t *testing.T) { t.Helper(); trusttest.Deny(t, p) }, fs.ErrPermission},
		{"nothing changed any more", func(*testing.T) {}, nil},
		{"a file that is gone", func(t *testing.T) {
			t.Helper()
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}, fs.ErrNotExist},
	} {
		t.Run(c.what, func(t *testing.T) {
			c.change(t)
			load := loadTrusting(func() trust.Who {
				return trustingWith(func(context.Context) (uint32, bool, error) { return gid, alone, nil }, noHome)
			})
			_, read := load.Read(p, 1<<20)
			judged := load.Judge(p)
			if !errors.Is(judged, c.want) || (read == nil) != (judged == nil) || read != nil && judged.Error() != read.Error() {
				t.Errorf("judged %v, read %v, want both %v", judged, read, c.want)
			}
		})
	}
}

// The account's group is read with a deadline, so systemd's userdb
// may answer for it, and its gid is admitted; an error, a timeout or a
// group not its alone admits none.
//
// What it costs when this fails: on stock Debian and Ubuntu, whose
// nsswitch names systemd beside files, a roster at 775 under a umask of
// 002 is refused though its group is the operator's own.
func TestTheAccountsGroupIsReadWithADeadline(t *testing.T) {
	t.Parallel()
	who := trustingWith(func(ctx context.Context) (uint32, bool, error) {
		at, ok := ctx.Deadline()
		if !ok || time.Until(at) > ownGroupWait {
			t.Errorf("the group was read with no deadline of at most %s", ownGroupWait)
		}
		return 1000, true, nil
	}, noHome)
	if who.Group == nil || !who.Group(1000) || who.Group(1001) {
		t.Errorf("the account's own gid 1000 alone is admitted; got %v", who.Group != nil)
	}
	for _, own := range []func(context.Context) (uint32, bool, error){
		func(context.Context) (uint32, bool, error) { return 1000, false, nil },
		func(context.Context) (uint32, bool, error) { return 1000, true, context.DeadlineExceeded },
	} {
		if trustingWith(own, noHome).Group != nil {
			t.Error("a group not read as the account's alone was admitted")
		}
	}
}

// noHome is a home that does not read.
func noHome() (string, error) { return "", errors.New("no home") }

// Inside a user namespace that maps no root, root's folders read as
// the kernel's overflow account, and trust takes it as root's only on / and
// the folders strictly between / and the folder OverflowAbove names. skein
// names the account's home, cleaned, and nothing where the home does not
// read as an absolute folder. Which names the overflow account passes on,
// the seven cases of the narrowing, is go-files' trust's, held by its
// own table over its /proc seam (trust's overflowabove_test.go); go-files
// exports no seam over those reads, so this test holds what skein hands it.
//
// What it costs when this fails: OverflowAbove unset, every roster read in
// a rootless container is refused with "/ is owned by uid:65534"; a home
// not clean, trust refuses every read on every system; a relative home
// guessed at, the overflow account is trusted on folders off home's way.
func TestTrustingNamesTheAccountsHomeAsOverflowAbove(t *testing.T) {
	t.Parallel()
	group := func(context.Context) (uint32, bool, error) { return 0, false, nil }
	for _, c := range []struct {
		name, home string
		err        error
		want       string
	}{
		{"an absolute home", rooted(t, "/box/someone"), nil, rooted(t, "/box/someone")},
		{"a home with a trailing separator", rooted(t, "/box/someone/"), nil, rooted(t, "/box/someone")},
		{"a home with a .. in it", rooted(t, "/box/x/../someone"), nil, rooted(t, "/box/someone")},
		{"a relative home", "box/someone", nil, ""},
		{"an empty home", "", nil, ""},
		{"a home that does not read", rooted(t, "/box/someone"), errors.New("no home"), ""},
	} {
		got := trustingWith(group, func() (string, error) { return c.home, c.err }).OverflowAbove
		if got != c.want {
			t.Errorf("%s (%q): OverflowAbove is %q, want %q", c.name, c.home, got, c.want)
		}
	}
	// testkit hands every test package a HOME of its own, absolute.
	if got := trusting().OverflowAbove; got == "" || !filepath.IsAbs(got) || filepath.Clean(got) != got {
		t.Errorf("trusting's OverflowAbove is %q, want the account's home, absolute and clean", got)
	}
}

// A read under the Who trusting hands trust, its home spelled with a
// trailing separator, still passes for a file this account owns: trust
// refuses every name with an OverflowAbove that is not clean, so a home
// cleaned too late would stop every roster read.
//
// What it costs when this fails: a $HOME ending in a separator stops every
// command that reads skein.toml or machine.toml.
func TestATrustedReadPassesUnderTheHomeTrustingNames(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := put(t, dir, "skein.toml", "[project]\n", os.FileMode(0o600))
	who := trustingWith(func(context.Context) (uint32, bool, error) { return 0, false, nil },
		func() (string, error) { return dir + string(filepath.Separator), nil })
	if b, err := readTrusted(p, 1<<20, who); err != nil || string(b) != "[project]\n" {
		t.Errorf("a file of this account's under OverflowAbove %q: %q, %v", who.OverflowAbove, b, err)
	}
}

// A machine.toml that is a link to a file this account owns, as a
// dotfile manager makes, is read, and a missing one is fs.ErrNotExist.
//
// What it costs when this fails: a dotfile-managed machine.toml stops
// skein, or a missing roster reads as refused, not as no roster.
func TestATrustedReadFollowsALinkTheAccountOwns(t *testing.T) {
	t.Parallel()
	dots := t.TempDir()
	put(t, dots, "machine.toml", "[guards]\n", os.FileMode(0o644))
	dir := t.TempDir()
	link := filepath.Join(dir, "machine.toml")
	if err := os.Symlink(filepath.Join(dots, "machine.toml"), link); err != nil {
		t.Fatal(err)
	}
	if b, err := ReadTrusted(link, 1<<20); err != nil || string(b) != "[guards]\n" {
		t.Errorf("a link to the account's own file: %q, %v", b, err)
	}
	if _, err := ReadTrusted(filepath.Join(dir, "skein.toml"), 1<<20); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v, want fs.ErrNotExist", err)
	}
}

// A link swapped in at the answered name after the judgement is
// refused by the read, and the file it names is not read.
//
// What it costs when this fails: the walk passes a plain file, a link to
// another file is renamed over it, and skein reads that one.
func TestATrustedReadRefusesALinkSwappedInAfterTheJudgement(t *testing.T) {
	t.Parallel()
	other := put(t, t.TempDir(), "elsewhere.toml", "[secret]\n", os.FileMode(0o644))
	dir := t.TempDir()
	p := filepath.Join(dir, "skein.toml")
	if err := os.Symlink(other, p); err != nil {
		t.Fatal(err)
	}
	if b, err := readAnswered(p, p, 1<<20); err == nil {
		t.Errorf("the read followed a link at the answered name: %q", b)
	}
}

// A config file that is a pipe is refused at once, never
// waited on, and one past the cap is refused whole.
//
// What it costs when this fails: a pipe where skein.toml stands stops every
// command that reads the roster, or a roster of gigabytes is read whole.
func TestATrustedReadRefusesAPipeAtOnceAndAFilePastTheCap(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "skein.toml")
	filestest.Pipe(t, p, os.FileMode(0o600))
	done := make(chan error, 1)
	go func() { _, err := ReadTrusted(p, 1<<20); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a pipe was read as a roster")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read waited on a pipe")
	}
	big := put(t, dir, "machine.toml", strings.Repeat("#", 11), os.FileMode(0o600))
	if b, err := ReadTrusted(big, 10); err == nil {
		t.Errorf("a file past the cap was read: %q", b)
	}
}

// readWords is line as a POSIX shell splits it into words: single quotes keep
// everything to the next one, double quotes everything but a backslash or a $
// (which this reader refuses), and a space ends a bare word.
func readWords(t *testing.T, line string) []string {
	t.Helper()
	var words []string
	var w strings.Builder
	in := false
	for i := 0; i < len(line); i++ {
		switch c := line[i]; c {
		case ' ':
			if in {
				words, in = append(words, w.String()), false
				w.Reset()
			}
		case '\'', '"':
			j := strings.IndexByte(line[i+1:], c)
			if j < 0 {
				t.Fatalf("%q: an open quote at %d", line, i)
			}
			if c == '"' && strings.ContainsAny(line[i+1:i+1+j], `\$`+"`") {
				t.Fatalf("%q: a double-quoted part this reader does not read", line)
			}
			w.WriteString(line[i+1 : i+1+j])
			i, in = i+1+j, true
		default:
			w.WriteByte(c)
			in = true
		}
	}
	if in {
		words = append(words, w.String())
	}
	return words
}

// What it costs when this fails: the fix skein prints for an unsafe folder
// is pasted into a shell and changes another path than the one named, or
// none, because a quote in the path is quoted twice or not at all.
func TestATrustedLineQuotesAQuoteOnce(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"/box/plain", "/box/it's here", "/box/a'b'c", "/box/$HELD `x`", `/box/back\slash`, "/box/a  b"} {
		line := fixLine(trust.Fix{Path: p, Clear: os.FileMode(0o022)})
		if got := readWords(t, line); len(got) != 3 || got[0] != "chmod" || got[2] != p {
			t.Errorf("%q: the shell reads %q, not chmod, a mode and the path", line, got)
		}
	}
	if line := fixLine(trust.Fix{Path: "/box/plain", Clear: os.FileMode(0o022)}); strings.ContainsAny(line, `'"`) {
		t.Errorf("%q: a word with nothing to quote was quoted", line)
	}
	// Planted: the quote doubled reads back as another path.
	if got := readWords(t, "chmod go-w '/box/it''s'"); got[2] == "/box/it's" {
		t.Error("a quote quoted twice was read back as the path")
	}
}

// What it costs when this fails: a person runs a fix their own account can't
// make, and nothing told them who can.
func TestAnAdminStepNamesWhoCanMakeIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		fix  trust.Fix
		want string
	}{
		// A step for an owner named by a SID is given only for a path with a drive.
		{trust.Fix{Path: `C:\acme\skein.toml`, Owner: "S-1-5-32-544"}, " (as an administrator)"},
		{trust.Fix{Path: "/acme/skein.toml", Owner: "uid:0"}, " (as an administrator)"},
	} {
		if line := fixLine(c.fix); !strings.HasSuffix(line, c.want) {
			t.Errorf("%q: the line does not end %q", line, c.want)
		}
	}
}

// rooted is the slash path p as this system writes an absolute one: itself
// where a path starts at /, and with the working folder's volume before it
// where a path has one.
func rooted(t *testing.T, p string) string {
	t.Helper()
	root, err := filepath.Abs(string(filepath.Separator))
	if err != nil {
		t.Fatal(err)
	}
	return root + filepath.FromSlash(strings.TrimPrefix(p, "/"))
}
