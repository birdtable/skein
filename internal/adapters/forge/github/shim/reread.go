package shim

// A repeated read asked by its version: GitHub answers one that has not
// changed with 304 and counts no call for it, so an agent that polls gh api
// spends its login's hour only on what is new.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/adapters/forge/github"
	"github.com/birdtable/skein/internal/kernel/runcost"
)

const (
	// readFor is how long a read asked by version may take.
	readFor = 5 * time.Minute
	// readMost is the largest answer a read may have here; one past it is
	// asked again as gh prints it.
	readMost = 4 << 20
	// keptMost is the largest answer kept, and keptReads how many are: past
	// it the ones kept first go.
	keptMost  = 1 << 20
	keptReads = 64
	// keptFor is how long an answer is kept, from when GitHub gave it: it may
	// be a private repo's, so one still asked for is asked in full again then.
	keptFor = 24 * time.Hour
)

// keptRead is what gh printed for a read, and the version (ETag) of it.
type keptRead struct {
	ETag string `json:"etag"`
	Out  []byte `json:"out"`
}

// readFlags are gh api's flags a read may carry and be asked by version:
// each leaves what gh prints a matter of the answer alone.
func readFlags() []string {
	return []string{"-X", flagMethod, "-H", flagHeader, "-q", flagJQ, "-p", "--preview", "--hostname", flagCache}
}

// varies is a jq filter whose output is not the answer's alone: it reads
// the clock or the environment.
var varies = regexp.MustCompile(`\b(now|env|ENV|input|debug|localtime|strflocaltime)\b`)

// byVersion is whether args are a read that can be asked by version: a gh
// api GET of the REST API of one page, with no flag but readFlags', no
// condition of its own, and an endpoint that names its repo itself.
func (c CLI) byVersion(args []string) bool {
	if c.Kept == "" || len(args) < 2 || args[0] != cmdAPI {
		return false
	}
	endpoint := ""
	for rest := args[1:]; len(rest) > 0; {
		word := rest[0]
		rest = rest[1:]
		if !strings.HasPrefix(word, "-") {
			if endpoint != "" {
				return false
			}
			endpoint = word
			continue
		}
		flag, value, inline := strings.Cut(word, "=")
		switch {
		case !slices.Contains(readFlags(), flag) || !inline && len(rest) == 0:
			return false
		case !inline:
			value, rest = rest[0], rest[1:]
		}
		if !steady(flag, value) {
			return false
		}
	}
	return endpoint != "" && endpoint != "graphql" && !strings.ContainsAny(endpoint, "{:")
}

// toATerminal is whether gh lays an answer out for a terminal, in colours of
// its own: this process prints to one, or the environment says to.
func (c CLI) toATerminal() bool {
	if os.Getenv("GH_FORCE_TTY") != "" || os.Getenv("CLICOLOR_FORCE") != "" { //nolint:forbidigo // the agent's own environment, as its gh reads it
		return true
	}
	return c.Terminal != nil && c.Terminal()
}

// streams are where gh's own stdout and stderr go.
func (c CLI) streams() (out, errOut *os.File) {
	if c.out != nil {
		return c.out, c.errOut
	}
	return os.Stdout, os.Stderr //nolint:forbidigo // the agent's gh prints on this process's own streams, as Run's proc.Foreground has it
}

// steady is whether flag's value leaves the call a GET without a condition,
// printed the same for the same answer.
func steady(flag, value string) bool {
	switch flag {
	case "-X", flagMethod:
		return strings.EqualFold(value, http.MethodGet)
	case "-H", flagHeader:
		return !strings.HasPrefix(strings.ToLower(strings.TrimSpace(value)), "if-")
	case "-q", flagJQ:
		return !varies.MatchString(value)
	}
	return true
}

// How one ask of a read ended.
type readEnd int

const (
	printed      readEnd = iota // the answer, or gh's failure, is printed
	otherVersion                // a 304 of a version that is not the one kept: nothing is printed
	tooMuch                     // an answer past readMost: nothing is printed
)

// read runs args, a read byVersion takes, and prints what gh would have: the
// kept answer where GitHub says that its version still holds. done is false
// where nothing was printed and the read is still to run as gh prints it.
func (c CLI) read(ctx context.Context, path string, args []string) (code int, done bool, err error) {
	file := c.keptFile(args)
	code, end, err := c.ask(ctx, path, args, file, readKept(file))
	if end == otherVersion { // gh's own cache may hold the 304 another read was given
		code, end, err = c.ask(ctx, path, uncached(args), file, keptRead{})
	}
	return code, end == printed, err
}

// ask runs args once, by the version of was where it has one, prints the
// answer and keeps it in file.
func (c CLI) ask(ctx context.Context, path string, args []string, file string, was keptRead) (int, readEnd, error) {
	ask := slices.Concat(args[:1], []string{"--include"}, args[1:])
	if was.ETag != "" {
		ask = append(ask, "-H", "If-None-Match: "+was.ETag)
	}
	ctx, stop := proc.StopContext(ctx)
	defer stop()
	runcost.Started(runcost.Name(Program, args...))
	defer runcost.Trace("gh " + cmdAPI)()
	r, err := proc.Run(ctx, proc.Cmd{Path: path, Args: ask, Env: os.Environ(), Timeout: readFor, MaxOutput: readMost}) //nolint:forbidigo // the agent's gh gets the agent's environment, whole
	var ended proc.Ended
	switch {
	case errors.As(err, &ended) && ended.Why == proc.WhyCap:
		return 0, tooMuch, nil
	case err != nil:
		return 1, printed, err
	}
	out, errOut := c.streams()
	status, header, body := github.Parted(r.Stdout)
	etag := header.Get("ETag")
	if status == http.StatusNotModified {
		if was.ETag == "" || etag != "" && !sameVersion(etag, was.ETag) {
			return 0, otherVersion, nil
		}
		_, err = out.Write(was.Out) // its file keeps its time, which keptFor counts from
		return 0, printed, err
	}
	_, outErr := out.Write(body)
	_, errErr := errOut.Write(r.Stderr)
	if r.Code == 0 && status == http.StatusOK && etag != "" && len(body) <= keptMost {
		keep(file, keptRead{ETag: etag, Out: body})
	}
	return r.Code, printed, cmp.Or(outErr, errErr)
}

// uncached is args without gh's own --cache.
func uncached(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		flag, _, inline := strings.Cut(args[i], "=")
		switch {
		case flag != flagCache:
			out = append(out, args[i])
			if slices.Contains(readFlags(), flag) && !inline && i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
		case !inline:
			i++
		}
	}
	return out
}

// sameVersion is whether two ETags name one version, as GitHub compares
// them: a weak one is the strong one's equal.
func sameVersion(a, b string) bool {
	return strings.TrimPrefix(a, "W/") == strings.TrimPrefix(b, "W/")
}

// keptFile is where the answer to args is kept: by what is asked, gh's own
// cache left out of it, and of which host.
func (c CLI) keptFile(args []string) string {
	sum := sha256.Sum256([]byte(strings.Join(append(uncached(args), os.Getenv("GH_HOST")), "\x00"))) //nolint:forbidigo // the host the agent's own gh would ask
	return filepath.Join(c.Kept, fmt.Sprintf("%x.json", sum[:16]))
}

// readKept is the read kept in file, none where it does not read.
func readKept(file string) keptRead {
	var k keptRead
	b, err := os.ReadFile(file) //nolint:gosec // skein's own file, named by a sum
	if err != nil || json.NewDecoder(bytes.NewReader(b)).Decode(&k) != nil {
		return keptRead{}
	}
	return k
}

// keep writes k to file, readable by this account alone, and lets go of the
// reads past keptReads. One not kept is asked in full the next time (R9).
func keep(file string, k keptRead) {
	b, err := json.Marshal(k)
	if err != nil || os.MkdirAll(filepath.Dir(file), 0o700) != nil || write.File(file, b, write.Mode(0o600)) != nil {
		return
	}
	letGo(filepath.Dir(file), time.Now())
}

// letGo removes from dir, which holds kept reads alone, each one kept
// longer than keptFor before now, and the oldest past keptReads.
func letGo(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // no read is kept yet, or none can be let go
	}
	type aged struct {
		path string
		at   time.Time
	}
	var all []aged
	for _, e := range entries {
		if i, err := e.Info(); err == nil {
			all = append(all, aged{filepath.Join(dir, e.Name()), i.ModTime()})
		}
	}
	slices.SortFunc(all, func(a, b aged) int { return a.at.Compare(b.at) })
	for i, a := range all {
		if i < len(all)-keptReads || now.Sub(a.at) > keptFor {
			_ = os.Remove(a.path) //nolint:errcheck // one left is let go the next time
		}
	}
}
