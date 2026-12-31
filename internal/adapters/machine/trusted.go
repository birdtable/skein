package machine

// A config file skein runs on, the roster's layers, machine.toml and the
// instruction files beside them, is read only when no other account can
// write it or a folder on its way: such a file names the
// commands skein starts with the operator's rights. go-files' trust judges
// the path; confine reads the answered path with no link followed, so a
// link swapped in after the judgement is refused, never read.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"al.essio.dev/pkg/shellescape"
	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/trust"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Untrusted is a config file another account can write, or that sits in a
// folder another account can write: what was seen, and the fix as commands.
type Untrusted struct {
	// Path is the file asked for.
	Path string
	// Unsafe is the walk's refusal: the name, what was seen and its fix.
	Unsafe *trust.Unsafe
}

// Error is one line: the file, what was seen, and the commands that fix it.
func (e *Untrusted) Error() string {
	s := fmt.Sprintf("%s is not read: %s", e.Path, e.Unsafe.Observed)
	if fix := fixLine(e.Unsafe.Fix); fix != "" {
		s += "; to fix it, run " + fix
	}
	return s
}

// Unwrap is the walk's refusal.
func (e *Untrusted) Unwrap() error { return e.Unsafe }

// ReadTrusted reads the config file at path, no more than limit bytes, once
// every name on its way passes: owned by root or this account and written by
// no other, a group admitted only where it is this account's alone. A file
// that is not there matches fs.ErrNotExist; a refusal is an *Untrusted.
func ReadTrusted(path string, limit int64) ([]byte, error) {
	return readTrusted(path, limit, trusting())
}

// TrustedLoad reads the config files of one load as ReadTrusted reads one:
// every name on each file's way is judged at its own read, and only whom
// they may belong to is looked up once, at the first. A caller lets it go
// with the load, so a group that changed is seen by the next.
type TrustedLoad struct{ who func() trust.Who }

// NewTrustedLoad is a load that has looked nothing up yet.
func NewTrustedLoad() TrustedLoad { return loadTrusting(trusting) }

// loadTrusting is a load whose files may belong to whom who answers, asked
// at the first read alone.
func loadTrusting(who func() trust.Who) TrustedLoad { return TrustedLoad{sync.OnceValue(who)} }

// Read is ReadTrusted, by the load's one lookup.
func (l TrustedLoad) Read(path string, limit int64) ([]byte, error) {
	return readTrusted(path, limit, l.who())
}

// Judge is Read's refusal of the file at path as it is now, by the load's
// one lookup, with nothing read from it.
func (l TrustedLoad) Judge(path string) error { return judgeTrusted(path, l.who()) }

// ownGroupWait is how long trusting reads the records of this account's
// group, systemd's userdb among them, before it trusts no group.
const ownGroupWait = 2 * time.Second

// trusting is whom a config file may belong to: root and this account, and
// this account's group where the system's records show it is its alone
// (Linux: the files, and systemd's userdb where nsswitch names systemd
// beside them, as stock Debian and Ubuntu do); on every other system no
// group. Inside a Linux user namespace that maps no root, as rootless
// containers run, root's folders read as the kernel's overflow account:
// that account is trusted as root on / and the folders strictly between /
// and this account's home, which root owns on the host by their path, and
// on no other name. It stands for every host account the
// namespace leaves out, so the file, its folder, the home itself and any
// folder off the home's way stay refused when it owns them.
func trusting() trust.Who {
	return trustingWith(trust.OwnGroupContext, os.UserHomeDir) //nolint:forbidigo // the account's home, read here alone since the config readers that call ReadTrusted are handed no Dirs
}

// trustingWith is trusting over ownGroup, read within ownGroupWait, and
// home: an error, a timeout or a group not this account's alone trusts no
// group, and a home that does not read as an absolute folder trusts the
// overflow account nowhere.
func trustingWith(ownGroup func(context.Context) (uint32, bool, error), home func() (string, error)) trust.Who {
	who := trust.Who{OverflowAbove: overflowAbove(home)}
	ctx, cancel := context.WithTimeout(context.Background(), ownGroupWait) //nolint:forbidigo // go.concurrency.1: bounded by ownGroupWait; the config loaders above take no context
	defer cancel()
	gid, ok, err := ownGroup(ctx)
	if err != nil || !ok {
		return who
	}
	who.Group = func(g uint32) bool { return g == gid }
	return who
}

// overflowAbove is home as trust's OverflowAbove takes it, absolute and
// clean, or "" where it does not read or is not absolute: trust refuses
// every read with a value that is not clean, so it is cleaned here, and a
// relative one is never guessed at.
func overflowAbove(home func() (string, error)) string {
	h, err := home()
	if err != nil || !filepath.IsAbs(h) {
		return ""
	}
	return filepath.Clean(h)
}

// readTrusted is ReadTrusted for who.
func readTrusted(path string, limit int64, who trust.Who) ([]byte, error) {
	answered, err := answeredFor(path, who)
	if err != nil {
		return nil, err
	}
	return readAnswered(path, answered, limit)
}

// judgeTrusted is readTrusted's refusal of path. The open is judged with the
// walk: a file given to root still passes the walk, and may no longer open.
func judgeTrusted(path string, who trust.Who) error {
	answered, err := answeredFor(path, who)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(answered))
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a read-only handle
	f, err := confine.OpenNoWait(root, filepath.Base(answered), os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	return f.Close()
}

// answeredFor is path with no link left in it, once every name on its way
// passes for who; a refusal is an *Untrusted.
func answeredFor(path string, who trust.Who) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	answered, err := trust.Path(abs, trust.File, who)
	if u := (*trust.Unsafe)(nil); errors.As(err, &u) {
		return "", &Untrusted{Path: path, Unsafe: u}
	}
	return answered, err
}

// readAnswered reads the file at answered, the path the walk answered for
// path, with no link followed at any name in its folder: one swapped in
// since is refused, and one past limit is a *TooBig.
func readAnswered(path, answered string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(answered))
	if err != nil {
		return nil, err
	}
	defer root.Close() //nolint:errcheck // a read-only handle
	b, err := confine.ReadCapped(root, filepath.Base(answered), limit)
	if errors.Is(err, confine.ErrOverCap) {
		return nil, overCap(root, path, filepath.Base(answered), limit, err)
	}
	return b, err
}

// TooBig is a config file that holds more than its cap: spec.TooBig, under
// the name this package has always given it.
type TooBig = spec.TooBig

// overCap is err, confine's refusal of name in root past limit, as a
// *TooBig with the size the handle reads; err itself when no size reads.
func overCap(root *os.Root, path, name string, limit int64, err error) error {
	st, serr := root.Lstat(name)
	if serr != nil {
		return err
	}
	return &TooBig{Path: path, Size: st.Size(), Limit: limit, Err: err}
}

// fixLine is fix as shell lines joined by " && ", "" when no command makes
// it; a step only an administrator can make, root among them, says so.
func fixLine(fix trust.Fix) string {
	steps, ok := fix.Commands()
	if !ok {
		return ""
	}
	lines := make([]string, 0, len(steps))
	for _, s := range steps {
		words := make([]string, 0, len(s.Argv))
		for _, w := range s.Argv {
			words = append(words, shellescape.Quote(w))
		}
		line := strings.Join(words, " ")
		if s.Admin {
			line += " (as an administrator)"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, " && ")
}

// ConfigFiles is the names of the files in dir, a folder of config files
// such as the kinds/ beside a roster, sorted; its folders are left out.
func ConfigFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
