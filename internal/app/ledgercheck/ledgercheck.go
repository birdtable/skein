// Package ledgercheck is skein verify's work: a fleet's ledger, as the
// Engine reads it from the fleet's database, checked by the ledger's own
// check (facts/ledger's Verify), one machine's chain at a time. It reads
// through the Engine's socket only, never the database itself, and writes
// nothing. The chain is checked whole in memory, as the Engine sends it.
package ledgercheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Chain is one machine's chain in a fleet's ledger, and what the check
// read of it.
type Chain struct {
	Machine string
	Report  ledger.Report
	// Hashes are the chain's lines' hashes by seq, as the Engine sent them.
	Hashes map[uint64]string
}

// Check reads project's ledger from the Engine through door, machine's
// chain or every machine's where machine is "", and checks each machine's
// chain on its own, in the order the Engine sends them. A line that names
// no machine it can read stays in the chain before it, whose check names it.
func Check(ctx context.Context, door spec.EngineLedger, project, machine string) ([]Chain, error) {
	var all bytes.Buffer
	if err := door.Ledger(ctx, project, machine, &all); err != nil {
		return nil, err
	}
	var chains []Chain
	var one bytes.Buffer
	name, started := "", false
	hashes := map[uint64]string{}
	check := func() error {
		rep, err := ledger.Verify(&one)
		if err != nil {
			return err
		}
		chains = append(chains, Chain{Machine: name, Report: rep, Hashes: hashes})
		one.Reset()
		hashes = map[uint64]string{}
		return nil
	}
	for line := range bytes.Lines(all.Bytes()) {
		var m struct {
			Machine string `json:"machine"`
			Seq     uint64 `json:"seq"`
			Hash    string `json:"hash"`
		}
		if json.Unmarshal(line, &m) != nil {
			m.Machine = name
		}
		if started && m.Machine != name {
			if err := check(); err != nil {
				return nil, err
			}
		}
		name, started = m.Machine, true
		hashes[m.Seq] = m.Hash
		one.Write(line)
	}
	if started {
		if err := check(); err != nil {
			return nil, err
		}
	}
	return chains, nil
}

// Since is how many lines of project's ledger, every machine's, were
// written after at, as the Engine reads it through door.
func Since(ctx context.Context, door spec.EngineLedger, project string, at time.Time) (int, error) {
	var all bytes.Buffer
	if err := door.Ledger(ctx, project, "", &all); err != nil {
		return 0, err
	}
	n := 0
	for line := range bytes.Lines(all.Bytes()) {
		var l struct {
			At time.Time `json:"at"`
		}
		if err := json.Unmarshal(line, &l); err != nil {
			return 0, fmt.Errorf("a line of %s's history can't be read: %w", project, err)
		}
		if l.At.After(at) {
			n++
		}
	}
	return n, nil
}

// Gap is the reason of the last gap line of project's ledger, every
// machine's, written at or after at, as the Engine reads it through door: ""
// where there is none.
func Gap(ctx context.Context, door spec.EngineLedger, project string, at time.Time) (string, error) {
	var all bytes.Buffer
	if err := door.Ledger(ctx, project, "", &all); err != nil {
		return "", err
	}
	var last ledger.Line
	for line := range bytes.Lines(all.Bytes()) {
		var l ledger.Line
		if err := json.Unmarshal(line, &l); err != nil {
			return "", fmt.Errorf("a line of %s's history can't be read: %w", project, err)
		}
		if l.Action == ledger.Gap && !l.At.Before(at) && !l.At.Before(last.At) {
			last = l
		}
	}
	return last.Reason, nil
}

// A Report is a fleet's chains as skein verify --json gives them: each
// machine's, and where it breaks, nil when it holds.
type Report struct {
	Schema  int           `json:"schema"`
	Project string        `json:"project"`
	Chains  []ChainReport `json:"chains"`
}

// A ChainReport is one machine's chain as the check read it.
type ChainReport struct {
	Machine   string `json:"machine"`
	Lines     int    `json:"lines"`
	Unchained int    `json:"unchained"`
	Head      string `json:"head"`
	Breaks    *Break `json:"breaks"`
	// Anchors are the chain's anchors and gaps, oldest first (Anchored).
	Anchors []Anchor `json:"anchors,omitempty"`
}

// A Break is the line that breaks a chain: its number from 1 in the
// machine's lines, its seq, and the ledger's kind for how it breaks.
type Break struct {
	Line int    `json:"line"`
	Seq  int64  `json:"seq"`
	Kind string `json:"kind"`
}

// Summary is project's chains as a Report.
func Summary(project string, chains []Chain) Report {
	rep := Report{Schema: 1, Project: project, Chains: []ChainReport{}}
	for _, c := range chains {
		v := ChainReport{Machine: c.Machine, Lines: c.Report.Lines, Unchained: c.Report.Unchained, Head: c.Report.Head}
		if b := c.Report.First; b != nil {
			v.Breaks = &Break{Line: b.Line, Seq: b.Seq, Kind: string(b.Kind)}
		}
		rep.Chains = append(rep.Chains, v)
	}
	return rep
}

// Broken is whether a chain in r breaks, or no longer holds a line it was
// anchored at.
func (r Report) Broken() bool {
	for _, c := range r.Chains {
		if c.Breaks != nil {
			return true
		}
		for _, a := range c.Anchors {
			if !a.Holds {
				return true
			}
		}
	}
	return false
}
