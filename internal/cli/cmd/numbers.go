package cmd

import "github.com/dustin/go-humanize"

// commas is n with its thousands marked, as a person reads a count.
func commas(n int) string { return humanize.Comma(int64(n)) }

// sizeOf is n bytes in binary units (12 KiB), a minus before a negative.
func sizeOf(n int64) string {
	if n < 0 {
		return "-" + humanize.IBytes(uint64(-n))
	}
	return humanize.IBytes(uint64(n))
}
