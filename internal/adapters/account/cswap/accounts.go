// Package cswap reads the account switcher's own files (claude-swap,
// cswap): each account's 5-hour and weekly usage and when each resets,
// which account is active, and the share at which the switcher moves on.
// It only reads. It never runs cswap,
// never writes its files, never switches, and never opens a credential: the
// files it reads hold usage and names, and the credential files beside them
// are not opened. It is the account adapter's reader half; the
// selection of a home and an account is the adapter's own (adapters/account).
package cswap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The files read, under the switcher's folder, as cswap 2026-10 lays it out
// (claude_swap/paths.py, usage_store.py, settings.py).
const (
	sequenceFile  = "sequence.json"    // the accounts, their order, the active one
	usageFile     = "cache/usage.json" // the last good reading per account, schemaVersion 2
	settingsFile  = "settings.json"    // autoswitch.threshold, when a person set it
	SessionsDir   = "sessions"         // cswap run's profiles: sessions/<num>-<email>/
	usageSchema   = 2                  // the usage table this reader knows
	defaultSwitch = 90.0               // cswap's own default threshold, settings.py
)

// Dir is the switcher's folder: SKEIN_CSWAP_DIR, then cswap's own rule, its
// data folder where the system's own layout gives each kind of folder a
// variable of its own (as XDG does) and ~/.claude-swap-backup elsewhere.
// go-files' appdirs says what the system's layout is, so none is named here.
// e is the environment it is read in.
func Dir(e environ.Env) (string, error) {
	if d := e.Get("SKEIN_CSWAP_DIR"); d != "" {
		return d, nil
	}
	if own, err := appdirs.Sources(appdirs.Native); err == nil && own.Data != own.State {
		f, err := appdirs.HereWith("claude-swap", appdirs.Native, e.Get)
		if err != nil {
			return "", err
		}
		return f.Data, nil
	}
	home := e.Home()
	if home == "" {
		return "", errNoHome
	}
	return filepath.Join(home, ".claude-swap-backup"), nil
}

// errNoHome is a switcher's folder asked for where no home is named.
var errNoHome = errors.New("the environment names no home folder, where the account switcher keeps its files")

// An Account is one account as the switcher last read it. A field it did
// not read is nil, never 0.
type Account struct {
	Number int
	// Name is the alias a person gave it, or its email.
	Name         string
	SessionPct   *float64
	WeekPct      *float64
	SessionReset *time.Time
	WeekReset    *time.Time
	// NoSession is a good reading whose weekly window is read and whose
	// five-hour window is absent: a plan with none open. It is read, with
	// no session share (SessionPct stays nil, never 0).
	NoSession bool
	// ReadAt is when the switcher last read the account's usage.
	ReadAt *time.Time
	Active bool
	// Why says what was not read for this account, "" when all of it was.
	Why string
	// Scoped are the model-scoped weekly windows the reading holds, by name
	// (scoped.go), and ScopedWhy why they could not be read, which
	// leaves the all-models windows read.
	Scoped    []Scoped
	ScopedWhy string
}

// UsageWindows are a's usage windows, its five-hour and weekly ones and the
// model-scoped weeks, each as full as the switcher read it, with its reset.
func (a Account) UsageWindows() []spec.UsageWindow {
	out := []spec.UsageWindow{{Pct: a.SessionPct, Reset: a.SessionReset}, {Pct: a.WeekPct, Reset: a.WeekReset}}
	for _, s := range a.Scoped {
		out = append(out, spec.UsageWindow{Pct: s.Pct, Reset: s.Reset})
	}
	return out
}

// Report is everything read from the switcher.
type Report struct {
	Dir      string
	Accounts []Account
	// Active is the active account's number, 0 when not read.
	Active int
	// SwitchPct is the share of the binding window at which cswap's
	// auto-switch moves on: settings.json's, or cswap's default of 90 where
	// the file does not set it. nil when the settings could not be read.
	SwitchPct *float64
	// Unread is what could not be read, file by file.
	Unread []string
}

// ErrNoSwitcher is a machine with no switcher folder: read, and none there.
var ErrNoSwitcher = spec.ErrNoSwitcher

// Read reads the switcher at dir. A missing folder is ErrNoSwitcher; a file
// that will not read leaves its fields nil and says so in Unread.
func Read(dir string) (Report, error) {
	r := Report{Dir: dir}
	if st, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return r, ErrNoSwitcher
	} else if err != nil {
		return r, err
	} else if !st.IsDir() {
		return r, fmt.Errorf("%s is not a folder", dir)
	}
	var seq struct {
		Active   int   `json:"activeAccountNumber"`
		Sequence []int `json:"sequence"`
		Accounts map[string]struct {
			Email string `json:"email"`
			Alias string `json:"alias"`
		} `json:"accounts"`
	}
	if err := readJSON(filepath.Join(dir, sequenceFile), &seq); err != nil {
		// The folder is there and its list is not: every account unread, said.
		r.Unread = append(r.Unread, sequenceFile+": "+err.Error())
		return r, nil //nolint:nilerr // unread is said in Unread, not failed
	}
	r.Active = seq.Active
	usage, why := readUsage(filepath.Join(dir, usageFile))
	if why != "" {
		r.Unread = append(r.Unread, usageFile+": "+why)
	}
	nums := make([]int, 0, len(seq.Accounts))
	for k := range seq.Accounts {
		if n, err := strconv.Atoi(k); err == nil {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	for _, n := range nums {
		rec := seq.Accounts[strconv.Itoa(n)]
		a := Account{Number: n, Name: rec.Alias, Active: n == seq.Active}
		if a.Name == "" {
			a.Name = rec.Email
		}
		row, ok := usage[strconv.Itoa(n)]
		switch {
		case usage == nil:
			a.Why = "the usage table could not be read (" + usageFile + ")"
		case !ok:
			a.Why = "the switcher has not read this account's usage"
		case row.Email != rec.Email:
			// A slot reused by another account: the row is someone else's.
			a.Why = "the usage row is for another account in this slot"
		default:
			a.fill(row)
		}
		r.Accounts = append(r.Accounts, a)
	}
	r.SwitchPct, why = readThreshold(filepath.Join(dir, settingsFile))
	if why != "" {
		r.Unread = append(r.Unread, settingsFile+": "+why)
	}
	return r, nil
}

// usageRow is one row of cache/usage.json: only the fields read.
type usageRow struct {
	Email     string   `json:"email"`
	FetchedAt *float64 `json:"fetchedAt"`
	LastError *string  `json:"lastError"`
	LastGood  *struct {
		FiveHour *window         `json:"five_hour"`
		SevenDay *window         `json:"seven_day"`
		Scoped   json.RawMessage `json:"scoped"`
	} `json:"lastGood"`
}

type window struct {
	Pct      *float64 `json:"pct"`
	ResetsAt string   `json:"resets_at"`
}

func readUsage(path string) (map[string]usageRow, string) {
	var doc struct {
		Schema   int                 `json:"schemaVersion"`
		Accounts map[string]usageRow `json:"accounts"`
	}
	if err := readJSON(path, &doc); err != nil {
		return nil, err.Error()
	}
	if doc.Schema != usageSchema {
		return nil, fmt.Sprintf("schema %d, and this skein reads %d", doc.Schema, usageSchema)
	}
	if doc.Accounts == nil {
		doc.Accounts = map[string]usageRow{}
	}
	return doc.Accounts, ""
}

func (a *Account) fill(row usageRow) {
	if row.FetchedAt != nil && *row.FetchedAt > 0 {
		t := time.Unix(0, int64(*row.FetchedAt*1e9)).UTC()
		a.ReadAt = &t
	}
	if row.LastGood == nil {
		a.Why = "the switcher holds no good reading for this account"
		if row.LastError != nil {
			a.Why += ": " + *row.LastError
		}
		return
	}
	if w := row.LastGood.FiveHour; w != nil {
		a.SessionPct, a.SessionReset = w.Pct, parseTime(w.ResetsAt)
	}
	if w := row.LastGood.SevenDay; w != nil {
		a.WeekPct, a.WeekReset = w.Pct, parseTime(w.ResetsAt)
	}
	a.Scoped, a.ScopedWhy = readScoped(row.LastGood.Scoped)
	switch {
	case a.WeekPct == nil && row.LastGood.FiveHour == nil:
		a.Why = "the reading holds no window"
	case a.WeekPct == nil:
		a.Why = "the reading holds one window only"
	case row.LastGood.FiveHour == nil:
		// cswap writes no five_hour key for a plan with none: read, and absent.
		a.NoSession = true
	case a.SessionPct == nil:
		a.Why = "the reading holds one window only"
	}
}

// parseTime is an ISO 8601 time as Python writes it, with or without its
// fraction; nil for anything else.
func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07:00", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

func readThreshold(path string) (*float64, string) {
	var doc struct {
		Autoswitch *struct {
			Threshold *float64 `json:"threshold"`
		} `json:"autoswitch"`
	}
	err := readJSON(path, &doc)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		v := defaultSwitch
		return &v, ""
	case err != nil:
		return nil, err.Error()
	case doc.Autoswitch == nil || doc.Autoswitch.Threshold == nil:
		v := defaultSwitch
		return &v, ""
	}
	return doc.Autoswitch.Threshold, ""
}

// maxFile is the most read of any switcher file: its tables are a few KiB.
const maxFile = 1 << 20

// readJSON decodes the switcher's file at path into v. The cap is on the
// handle, and a pipe, or anything else not a regular file, is refused at
// once, never waited on; a link is followed.
func readJSON(path string, v any) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	b, err := nowait.Read(abs, maxFile)
	if errors.Is(err, nowait.ErrOverCap) {
		return fmt.Errorf("more than the %d bytes this reader takes", maxFile)
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// For is the account a session runs on, from the folder its record was read
// in: the default config home's sessions run on the active account, since
// they share the one login the switcher rewrites, and a cswap run profile's
// on the account its folder names. 0 is unread: a folder the switcher does
// not manage, or a report with no active account.
func (r Report) For(sessions, claudeHome string) int {
	sessions = filepath.Clean(sessions)
	if claudeHome != "" && sessions == filepath.Join(filepath.Clean(claudeHome), "sessions") {
		return r.Active
	}
	if r.Dir == "" {
		return 0
	}
	rel, err := filepath.Rel(filepath.Join(r.Dir, SessionsDir), sessions)
	if err != nil || strings.HasPrefix(rel, "..") {
		return 0
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 2 || parts[1] != "sessions" {
		return 0
	}
	num, _, ok := strings.Cut(parts[0], "-")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(num)
	if err != nil {
		return 0
	}
	return n
}

// Named is the account numbered n, and false when there is none.
func (r Report) Named(n int) (Account, bool) {
	for _, a := range r.Accounts {
		if a.Number == n {
			return a, true
		}
	}
	return Account{}, false
}

// The label rule and the methods the selection reads an account by, moved here with their
// types.

// labelOK is what a label may be: it names a home in the view and the
// roster, so it is a short word, never a path.
var labelOK = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// CheckLabel is an error for a label that is not one.
func CheckLabel(l string) error {
	if !labelOK.MatchString(l) {
		return fmt.Errorf("account label %q is not a short lowercase word (a-z, 0-9, - and _)", l)
	}
	return nil
}

// Label is the account's name outside this machine: its alias when it is
// a label, otherwise account-<n>. Never its email.
func (a Account) Label() string {
	if CheckLabel(a.Name) == nil && !strings.Contains(a.Name, "@") {
		return a.Name
	}
	return "account-" + strconv.Itoa(a.Number)
}

// Number is the account an alias, label or number names, 0 for none.
func (r Report) Number(name string) int {
	for _, a := range r.Accounts {
		if a.Name == name || a.Label() == name || strconv.Itoa(a.Number) == name {
			return a.Number
		}
	}
	return 0
}

// AccountOf is the account h runs on now: the active one for the home cswap
// switches, a profile's own, or false when it is not known. Read at each
// reading, so a swap since the last one is seen at the next.
func (r Report) AccountOf(h spec.ConfigHome) (Account, bool) {
	n := h.Account
	if h.Switched {
		n = r.Active
	}
	if n == 0 {
		return Account{}, false
	}
	return r.Named(n)
}
