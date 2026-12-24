package account

// The Claude config homes on this machine, and the account each runs on.
// Everything Claude keeps per account lives under one home, the folder
// CLAUDE_CONFIG_DIR names ("All settings, session history, and plugins are
// stored under this path", code.claude.com/docs/en/env-vars, read
// 2026-10-20), so skein reads each home on its own and names it by a label:
// never its path, which holds a person's user name, and never an email.
// This is the selection: which home and account a start runs on. What cswap's
// files say is the reader's, accounts.go, reading.go and source.go (#795).

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/adapters/account/cswap"
	"github.com/birdtable/skein/internal/kernel/folder"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The sources a home is found in, in D22's discovery order.
const (
	FromCswap   = "cswap"   // a cswap run profile, <cswap>/sessions/<num>-<slug>/
	FromMachine = "machine" // machine.toml's [accounts] homes
	FromDefault = "default" // ~/.claude, or what CLAUDE_CONFIG_DIR names
)

// A Home is one config home: spec's, so the runtime takes the homes this
// finds without importing accounts (ruling 48).
type Home = spec.ConfigHome

// An Extra is one home machine.toml names: [[accounts.homes]].
type Extra struct {
	Label   string
	Dir     string
	Account string // a cswap alias or number, "" when it is not cswap's
}

// Discover is every home, in D22's order: cswap's profiles, machine.toml's
// homes, then def, the default the runtime's environment names. A folder two
// sources name is the first's. A home that will not read is kept with its
// Err, and a machine.toml home from ~ is read from d's home, an Err where
// that was not read.
func Discover(d paths.Dirs, r Report, extra []Extra, def spec.Home) []Home { //nolint:gocognit // as on main; the signature only takes the run's Dirs
	var out []Home
	seen := map[string]bool{}
	labels := map[string]bool{}
	add := func(h Home) {
		key := resolve(h.Dir)
		if h.Dir != "" && seen[key] {
			return
		}
		seen[key] = true
		if key == resolve(def.Dir) {
			h.Default, h.Switched = def.Default, true
			if def.Default {
				h.Dir = def.Dir // the runtime's own spelling, whose parent holds its global state
			}
		}
		base, n := h.Label, 2
		for labels[h.Label] {
			h.Label = fmt.Sprintf("%s-%d", base, n)
			n++
		}
		labels[h.Label] = true
		out = append(out, h)
	}
	if r.Dir != "" {
		profiles := filepath.Join(r.Dir, cswap.SessionsDir)
		entries, err := folder.Entries(profiles)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			add(Home{Label: "cswap-profiles", Source: FromCswap, Err: err})
		default:
			for _, e := range entries {
				num, _, ok := strings.Cut(e.Name(), "-")
				n, convErr := strconv.Atoi(num)
				if !e.IsDir() || !ok || convErr != nil || n <= 0 {
					continue
				}
				label := "account-" + num
				if a, ok := r.Named(n); ok {
					label = a.Label()
				}
				add(Home{Label: label, Dir: filepath.Join(profiles, e.Name()), Source: FromCswap, Account: n})
			}
		}
	}
	for _, x := range extra {
		dir, xerr := d.Expand(x.Dir)
		h := Home{Label: x.Label, Dir: dir, Source: FromMachine}
		if err := CheckLabel(x.Label); err != nil {
			h.Err = err
		} else if xerr != nil {
			h.Dir, h.Err = x.Dir, xerr
		} else if st, err := os.Stat(h.Dir); err != nil {
			h.Err = err
		} else if !st.IsDir() {
			h.Err = fmt.Errorf("%s is not a folder", x.Label)
		}
		if x.Account != "" {
			h.Account = r.Number(x.Account)
		}
		add(h)
	}
	add(Home{Label: FromDefault, Dir: def.Dir, Source: FromDefault})
	return out
}

// ErrNoHome is a roster's account that names no home skein knows.
var ErrNoHome = errors.New("no config home is that account")

// Auto is the roster's account value for cswap's choice: the home it
// switches, on whichever account is active at the start.
const Auto = "auto"

// Choose is the home a start runs in for the roster's account: "" and auto
// are the home cswap switches; a pin is a home's label or an account's
// alias, label or number.
func Choose(pin string, homes []Home, r Report) (Home, error) {
	if pin == "" || pin == Auto {
		for _, h := range homes {
			if h.Switched {
				return h, nil
			}
		}
		return Home{}, fmt.Errorf("%w: auto needs the default home", ErrNoHome)
	}
	for _, h := range homes {
		if h.Label == pin {
			return h, nil
		}
	}
	if n := r.Number(pin); n > 0 {
		for _, h := range homes {
			if h.Account == n {
				return h, nil
			}
		}
		// The account has no profile of its own, so it is reached only
		// when cswap makes it the active one in the default home.
		return Home{}, fmt.Errorf("%w: %s has no home of its own; cswap must make it active, or pin a home", ErrNoHome, pin)
	}
	return Home{}, fmt.Errorf("%w: %q", ErrNoHome, pin)
}

// Match is the account a start pinned to pin runs on, chosen from homes
// and the switcher's report r: Choose's home by its label, with the
// account that home runs on, and Choose's errors. The account's label is
// left empty where the home could not be read or no account is known for
// it (R5). It holds no folder.
func Match(pin string, homes []Home, r Report) (spec.Account, error) {
	h, err := Choose(pin, homes, r)
	if err != nil {
		return spec.Account{}, err
	}
	a := spec.Account{Home: h.Label, Switched: h.Switched}
	if h.Err == nil {
		if acct, ok := r.AccountOf(h); ok {
			a.Label = acct.Label()
		}
	}
	return a, nil
}

// DirOf is the folder of the home a names, and whether it is the default
// home, which a session runs in with CLAUDE_CONFIG_DIR unset. The label
// to folder step is here and in Choose, and nowhere above.
func DirOf(a spec.Account, homes []Home) (dir string, isDefault bool, ok bool) {
	for _, h := range homes {
		if h.Label == a.Home {
			return h.Dir, h.Default, true
		}
	}
	return "", false, false
}

// resolve is p with its links followed where it exists, else cleaned: the
// key two spellings of one folder share. p is absolute, or ~ that no home
// expanded, which keys as written and so matches no other home.
func resolve(p string) string {
	if p == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Found is what a command reads once about the machine's accounts: the
// homes, and the switcher's report and what of it could not be read.
type Found struct {
	Homes     []Home
	Report    Report
	ReportErr error // ErrNoSwitcher on a machine without one
}

// OnMachine reads the switcher at cswap and discovers the homes, among them
// the extra ones machine.toml names (the caller reads that file), with def
// the default the runtime's environment names (its EnvHome), and d's home
// for a machine.toml home written from ~.
func OnMachine(d paths.Dirs, cswap string, extra []Extra, def spec.Home) Found {
	var f Found
	f.Report, f.ReportErr = Read(cswap)
	f.Homes = Discover(d, f.Report, extra, def)
	return f
}

// Pathless is err without the path a file error carries, for what leaves
// this machine: a path under a home folder names its user.
func Pathless(err error) string { return redact.Pathless(err) }

// A Place is where a start with the roster's account would run, by label:
// the home Choose picks and the account that home runs on now.
type Place struct {
	Pin  string // the roster's value: "" is auto
	Home string // "" when no home is chosen, and Err says why
	// Account is the account's label, "" when it is unread (R5): a home
	// cswap does not manage, or a switcher that could not be read.
	Account string
	// Active is an account read as cswap's active one, in the home it
	// switches, so a swap before the start moves it.
	Active bool
	Err    error
}

// Place is where a start pinned to pin runs, read now.
func (f Found) Place(pin string) Place {
	p := Place{Pin: pin}
	a, err := f.Account(pin)
	if err != nil {
		p.Err = err
		return p
	}
	p.Home, p.Account = a.Home, a.Label
	p.Active = a.Label != "" && a.Switched
	return p
}

// HomeOf is the folder of the config home a start pinned to pin runs in,
// as a start finds it, or why it can't be told.
func (f Found) HomeOf(pin string) (string, error) {
	acct, err := f.Account(pin)
	if err != nil {
		return "", err
	}
	dir, _, ok := DirOf(acct, f.Homes)
	if !ok {
		return "", fmt.Errorf("no config home holds the account %s", acct.Label)
	}
	return dir, nil
}

// Account is the account a start pinned to pin runs on (Match), with its
// label left empty where the switcher could not be read (R5).
func (f Found) Account(pin string) (spec.Account, error) {
	a, err := Match(pin, f.Homes, f.Report)
	if err != nil {
		return spec.Account{}, err
	}
	if f.ReportErr != nil {
		a.Label = ""
	}
	return a, nil
}

// String is the place as the plan prints it: "home work (account-1)".
func (p Place) String() string {
	if p.Err != nil {
		return "home unread: " + Pathless(p.Err)
	}
	return "home " + p.Home + " (" + p.AccountOr() + ")"
}

// AccountOr is the account's label, or "account unread".
func (p Place) AccountOr() string {
	if p.Account == "" {
		return "account unread"
	}
	return p.Account
}
