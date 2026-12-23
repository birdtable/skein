// Package read reads Claude Code's session records, the
// ~/.claude/sessions/<pid>.json files it writes while a session runs, into
// the kernel's spec.SessionRead. It only reads: nothing here
// writes a file of Claude's, or starts, signals or stops a process.
package read

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// record is one ~/.claude/sessions/<pid>.json as Claude Code writes it
// while the session runs, by its keys. Only the fields skein reads are
// named; it converts to a spec.Session field for field.
type record struct {
	PID             int    `json:"pid"`
	ProcStart       string `json:"procStart"`
	SessionID       string `json:"sessionId"`
	Cwd             string `json:"cwd"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	StartedAt       int64  `json:"startedAt"`
	StatusUpdatedAt int64  `json:"statusUpdatedAt"`
	Version         string `json:"version"`
	RemoteLink      string `json:"bridgeSessionId,omitempty"`
	Kind            string `json:"kind,omitempty"`
	WaitingFor      string `json:"waitingFor,omitempty"`
	ShortID         string `json:"id,omitempty"`
	BgState         string `json:"state,omitempty"`
}

// MaxRecord is the most read of one record file. A record is a few hundred
// bytes; a bigger file is not one Claude wrote.
const MaxRecord = 64 << 10

// Records reads every <pid>.json in dir, newest pid order not implied. A
// missing dir is no sessions, not an error: Claude makes it on its first run.
// One that is a file, or lies below one, was not read and is an error: Windows
// answers "not there" for it too, so the folders above are asked.
// Files that are not <pid>.json, such as the .key files beside them, are not
// opened.
func Records(dir string) ([]spec.SessionRead, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		// Nearest stops at a file on its way up; what it looks for is no matter
		if _, err = confine.Nearest(dir, filepath.Base(dir), ""); err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	var out []spec.SessionRead
	for _, e := range entries {
		name := e.Name()
		stem, ok := strings.CutSuffix(name, ".json")
		if !ok || e.IsDir() || !digits(stem) {
			continue
		}
		path := filepath.Join(dir, name)
		out = append(out, readRecord(path))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func readRecord(path string) spec.SessionRead {
	b, err := readCapped(path, MaxRecord)
	if err != nil {
		return spec.SessionRead{Path: path, Err: err, Source: spec.SourceRecord}
	}
	rd := Parse(b)
	rd.Path = path
	return rd
}

// Parse is one record file's bytes, read. It never panics, and what
// does not read is the Read's Err.
func Parse(b []byte) spec.SessionRead {
	var r record
	torn := false
	if err := json.Unmarshal(b, &r); err != nil {
		// Claude rewrites the file in place, so a read can land mid-write,
		// or find a whole record with the tail of a longer one after it.
		dec := json.NewDecoder(bytes.NewReader(b))
		r = record{}
		if dec.Decode(&r) != nil {
			return spec.SessionRead{Err: err, Source: spec.SourceRecord}
		}
		torn = true
	}
	// The list's keys are never a record's: a file that holds them is read
	// for the keys a record has.
	r.Kind, r.WaitingFor, r.ShortID, r.BgState = "", "", "", ""
	r.ProcStart = startText(r.ProcStart)
	if r.PID <= 0 || r.Cwd == "" {
		return spec.SessionRead{Record: spec.Session(r), Err: errors.New("the record names no pid or folder"), Source: spec.SourceRecord}
	}
	return spec.SessionRead{Record: spec.Session(r), Source: spec.SourceRecord, Torn: torn}
}

// filetimeEpoch is 1970 as a FILETIME, 100 ns intervals since 1601.
const filetimeEpoch = 116444736000000000

// startText is a record's procStart as skein writes a process's start
// (spec.Proc.Start). Claude writes a FILETIME on Windows, which is that time
// to the second here. A number below 1970's is Linux's clock ticks, which no
// uptime takes that far, and is kept, as is a text.
func startText(wrote string) string {
	n, err := strconv.ParseInt(wrote, 10, 64)
	if err != nil || n < filetimeEpoch {
		return wrote
	}
	return time.Unix((n-filetimeEpoch)/10_000_000, 0).UTC().Format(spec.ProcStartLayout)
}

// readCapped is path's bytes, refused when the file holds more than limit.
// A pipe, or anything else not a regular file, is refused at once, never
// waited on, and a link is followed as the system follows it.
func readCapped(path string, limit int64) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	b, err := nowait.Read(abs, limit)
	if errors.Is(err, nowait.ErrOverCap) {
		return nil, fmt.Errorf("more than the %d bytes a record holds", limit)
	}
	return b, err
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
