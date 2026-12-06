package main

import (
	"regexp"
	"strconv"
)

// Init is one line of GODEBUG=inittrace=1: a package's init, when it began
// and how long it took.
type Init struct {
	Pkg     string
	StartMS float64 // since the process began
	ClockMS float64 // the init's own wall time
	Bytes   int64
	Allocs  int64
}

// initLine is Go's line: "init pkg @0.008 ms, 0.5 ms clock, 16 bytes, 2 allocs".
var initLine = regexp.MustCompile(`^init (\S+) @([0-9.]+) ms, ([0-9.]+) ms clock, (\d+) bytes, (\d+) allocs$`)

// ParseTrace reads the inits out of a child's stderr and ignores every other
// line, which is where the hook's own words go.
func ParseTrace(stderr string) []Init {
	var out []Init
	start := 0
	for i := 0; i <= len(stderr); i++ {
		if i < len(stderr) && stderr[i] != '\n' {
			continue
		}
		m := initLine.FindStringSubmatch(stderr[start:i])
		start = i + 1
		if m == nil {
			continue
		}
		s, _ := strconv.ParseFloat(m[2], 64)
		c, _ := strconv.ParseFloat(m[3], 64)
		b, _ := strconv.ParseInt(m[4], 10, 64)
		a, _ := strconv.ParseInt(m[5], 10, 64)
		out = append(out, Init{Pkg: m[1], StartMS: s, ClockMS: c, Bytes: b, Allocs: a})
	}
	return out
}

// TotalMS is the time all the inits took.
func TotalMS(in []Init) float64 {
	var t float64
	for _, i := range in {
		t += i.ClockMS
	}
	return t
}
