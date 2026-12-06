// Package perf makes the made-up state folder every counted bound in the
// view and the index is held to: agents, spool days, ledger
// lines, config records and fake transcripts, in the sizes a caller asks for
// and from a seed. A test asks for ten agents and five days; a perf run for a
// hundred agents and four hundred days. The bounds are counted in lines and
// files, never timed, so a loaded machine cannot flake them (B-618 to B-622).
//
// One seed writes one folder, byte for byte: nothing here reads the clock,
// the environment or the machine, and every time is a day of the made-up
// project, counted from Epoch. It is tooling, outside the layers, and names
// no project but acme (R7).
package perf

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Epoch is the first day of the made-up project; day d is Epoch plus d days.
func Epoch() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// Spec is what to write. Every size is a count.
type Spec struct {
	Agents int    // agents, each with a config record and one transcript
	Days   int    // spool days, one file per day
	Lines  int    // spool lines per agent per day, and transcript lines per agent
	Seed   uint64 // one seed, one folder
}

// Counts is what a Generate wrote, as counted while writing it.
type Counts struct {
	Agents      int // config records
	Days        int // spool files
	SpoolLines  int // Agents x Days x Lines
	LedgerLines int // one per agent per day
	Transcripts int // one per agent
	Transcript  int // transcript lines, Lines per agent
}

// Generate writes the folder under dir, which must exist, and says what it wrote.
func Generate(dir string, s Spec) (Counts, error) {
	if s.Agents < 1 || s.Days < 1 || s.Lines < 1 {
		return Counts{}, fmt.Errorf("perf: %+v asks for no agent, day or line", s)
	}
	r := rand.New(rand.NewPCG(s.Seed, 2026)) //nolint:gosec // a made-up fleet: one seed, one fleet
	c := Counts{Agents: s.Agents, Days: s.Days, Transcripts: s.Agents}
	files := map[string]*strings.Builder{}
	put := func(name string) *strings.Builder {
		if files[name] == nil {
			files[name] = &strings.Builder{}
		}
		return files[name]
	}
	for a := range s.Agents {
		fmt.Fprintf(put(filepath.Join("config", agentName(a)+".toml")),
			"name = %q\nkind = %q\nmax = %d\n", agentName(a), pick(r, kinds()), 1+r.IntN(4))
	}
	for d := range s.Days {
		day := Epoch().AddDate(0, 0, d)
		spool := put(filepath.Join("spool", "acme", day.Format("2006-01-02")+".jsonl"))
		for a := range s.Agents {
			for l := range s.Lines {
				at := day.Add(time.Duration(l*86400/s.Lines+r.IntN(60)) * time.Second)
				fmt.Fprintf(spool, "{\"at\":%q,\"agent\":%q,\"event\":%q,\"n\":%d}\n",
					at.Format(time.RFC3339), agentName(a), pick(r, events()), r.IntN(1000))
				c.SpoolLines++
			}
			fmt.Fprintf(put(filepath.Join("ledger", "runs.jsonl")), "{\"at\":%q,\"agent\":%q,\"action\":%q,\"why\":%q}\n",
				day.Add(time.Duration(a)*time.Second).Format(time.RFC3339), agentName(a), pick(r, actions()), "counted")
			c.LedgerLines++
		}
	}
	for a := range s.Agents {
		c.Transcript += transcript(put(filepath.Join("claude", "projects", "acme", agentName(a)+".jsonl")), r, a, s)
	}
	for name, b := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return Counts{}, err
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
			return Counts{}, err
		}
	}
	return c, nil
}

func kinds() []string { return []string{"builder", "fixer", "reviewer", "lead"} }
func events() []string {
	return []string{"SessionStart", "PreToolUse", "PostToolUse", "Stop", "FileChanged"}
}
func actions() []string { return []string{"start", "stop", "park", "send"} }

// pick is one of list, drawn from r.
func pick(r *rand.Rand, list []string) string { return list[r.IntN(len(list))] }

func agentName(i int) string { return fmt.Sprintf("agent-%03d", i) }

// Digest is one hash over every file under dir: its path, then its bytes,
// in path order, so two folders are the same bytes when their digests are.
func Digest(dir string) (string, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			names = append(names, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("perf: no file under " + dir)
	}
	h := sha256.New()
	for _, p := range names { // WalkDir is in lexical order
		rel, _ := filepath.Rel(dir, p) //nolint:errcheck // p is under dir
		b, err := os.ReadFile(p)       //nolint:gosec // a folder this package wrote
		if err != nil {
			return "", err
		}
		h.Write([]byte(filepath.ToSlash(rel) + "\x00" + strconv.Itoa(len(b)) + "\x00"))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
