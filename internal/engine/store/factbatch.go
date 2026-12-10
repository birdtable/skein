//go:build cgo

package store

// A note's facts as few statements as DuckDB takes them: each statement
// is parsed, bound and planned whole, so a table's rows go in one
// statement of many rows, not one statement a row.

import (
	"fmt"
	"strings"
)

// batchRows is the most rows one statement carries.
const batchRows = 128

// A stmt is one statement and its arguments, what naming it in its error.
type stmt struct {
	what, q string
	args    []any
}

// A batch is one table's rows, written as head, one tuple a row, and tail.
// A row's key is what its conflict clause matches: an upsert may not meet
// the same key twice in one statement, so a key's later rows go in a later
// statement, in their order, and the batch ends as the rows one at a time
// did.
type batch struct {
	head, tail string
	width      int
	rows       [][]any
	keys       []string
}

// newBatch is a batch of rows of width columns.
func newBatch(head, tail string, width int) *batch {
	return &batch{head: head, tail: tail, width: width}
}

// add is a row of b's width, its key made of key's parts.
func (b *batch) add(key []any, args ...any) {
	b.rows = append(b.rows, args)
	var k strings.Builder
	for _, part := range key {
		fmt.Fprintf(&k, "%v\x00", part)
	}
	b.keys = append(b.keys, k.String())
}

// stmts is the batch as statements: the rows in waves, a key at most once a
// wave, each wave cut at batchRows.
func (b *batch) stmts() []stmt {
	if len(b.rows) == 0 {
		return nil
	}
	seen := map[string]int{}
	var waves [][][]any
	for i, row := range b.rows {
		n := seen[b.keys[i]]
		seen[b.keys[i]] = n + 1
		if n == len(waves) {
			waves = append(waves, nil)
		}
		waves[n] = append(waves[n], row)
	}
	tuple := "(" + strings.TrimSuffix(strings.Repeat("?, ", b.width), ", ") + ")"
	var out []stmt
	for _, wave := range waves {
		for start := 0; start < len(wave); start += batchRows {
			rows := wave[start:min(start+batchRows, len(wave))]
			args := make([]any, 0, len(rows)*b.width)
			tuples := make([]string, len(rows))
			for i, r := range rows {
				tuples[i] = tuple
				args = append(args, r...)
			}
			out = append(out, stmt{q: b.head + strings.Join(tuples, ", ") + b.tail, args: args})
		}
	}
	return out
}
