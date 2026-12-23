package edit

import (
	"bytes"
	"slices"
)

// keepAbove is out, which is src with what line line opens taken away, with
// the comments above it that are not its own put back. toml-edit takes every
// comment and blank line above what it deletes; the ones that touch the line
// are its own, and any a blank line parts from it are the block's before.
func keepAbove(src, out []byte, line int) []byte {
	lines := bytes.SplitAfter(src, []byte("\n"))
	own := line - 1
	for own > 0 && bytes.HasPrefix(bytes.TrimSpace(lines[own-1]), []byte("#")) {
		own--
	}
	first := own
	for first > 0 && above(lines[first-1]) {
		first--
	}
	last := own // past the last comment to keep, without the blank lines under it
	for last > first && blank(lines[last-1]) {
		last--
	}
	if last == first {
		return out // blank lines alone, which go with what they part
	}
	start := len(bytes.Join(lines[:first], nil))
	if !bytes.HasPrefix(out, src[:start]) {
		return out // more than the line was changed, so where they go is not known
	}
	rest := out[start:]
	if after, _, _ := bytes.Cut(rest, []byte("\n")); len(rest) > 0 && !blank(after) {
		last = own // the blank lines still part the comment from what is next
	}
	return slices.Concat(out[:start], bytes.Join(lines[first:last], nil), rest)
}

// above is whether line is a comment or blank.
func above(line []byte) bool { return blank(line) || bytes.TrimSpace(line)[0] == '#' }

// blank is whether line holds nothing.
func blank(line []byte) bool { return len(bytes.TrimSpace(line)) == 0 }
