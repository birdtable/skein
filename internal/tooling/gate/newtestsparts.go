package main

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// A part is one of the hosted run's jobs side by side, k of n. The zero value is the whole list.
type part struct{ k, n int }

// deal is the tests of tests that are the part's, said, dealt by the seconds the file times lists;
// all of them for the whole list.
func (p part) deal(tests map[string][]string, times string, o *lines) (map[string][]string, error) {
	if p.n == 0 {
		return tests, nil
	}
	all := countTests(tests)
	secs, err := readTimes(times)
	if err != nil {
		return nil, err
	}
	mine := p.share(tests, secs)
	o.f("new-tests: part %d of %d: %d of %d changed tests\n", p.k, p.n, countTests(mine), all)
	return mine, nil
}

// share is the part's tests, dealt by the seconds times lists, one not listed counting as
// unlisted: the heaviest first, each to the part with the least time so far, then the fewest
// tests, then the first, so the n parts hold each test exactly once. With nothing listed the
// tests, sorted by package and then name, are dealt in turn.
func (p part) share(tests map[string][]string, times map[testID]float64) map[string][]string {
	if p.n == 0 {
		return tests
	}
	var all []testID
	for pkg, names := range tests {
		for _, name := range names {
			all = append(all, testID{pkg, name})
		}
	}
	secs := func(t testID) float64 {
		if s, ok := times[t]; ok {
			return s
		}
		return unlisted
	}
	slices.SortFunc(all, func(a, b testID) int {
		return cmp.Or(cmp.Compare(secs(b), secs(a)), cmp.Compare(a.pkg, b.pkg), cmp.Compare(a.name, b.name))
	})
	load, held, out := make([]float64, p.n), make([]int, p.n), map[string][]string{}
	for _, t := range all {
		k := 0
		for i := range load {
			if cmp.Or(cmp.Compare(load[i], load[k]), cmp.Compare(held[i], held[k])) < 0 {
				k = i
			}
		}
		load[k] += secs(t)
		held[k]++
		if k == p.k-1 {
			out[t.pkg] = append(out[t.pkg], t.name)
		}
	}
	for _, names := range out {
		slices.Sort(names)
	}
	return out
}

// A testID is one test: its package as ./folder and its name.
type testID struct{ pkg, name string }

// unlisted is the seconds a test the times file does not list is dealt as.
const unlisted = 1.0

// readTimes reads the times file, a test a line: its package, its name and the seconds new-tests
// said it took; blank lines and # lines are comments. No file named, or none there, lists no test.
func readTimes(file string) (map[testID]float64, error) {
	if file == "" {
		return nil, nil
	}
	body, err := os.ReadFile(file) //nolint:gosec // the table the Taskfile names
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	times, n := map[testID]float64{}, 0
	for line := range strings.Lines(string(body)) {
		n++
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		s := -1.0
		if len(f) == 3 {
			if v, err := strconv.ParseFloat(f[2], 64); err == nil {
				s = v
			}
		}
		if !(s >= 0) || math.IsInf(s, 1) {
			return nil, fmt.Errorf("%s:%d: want <package> <test> <seconds>, got %q", file, n, strings.TrimSpace(line))
		}
		times[testID{f[0], f[1]}] = s
	}
	return times, nil
}

// readPart reads "k/n", k from 1 to n.
func readPart(s string) (part, bool) {
	ks, ns, _ := strings.Cut(s, "/")
	k, kerr := strconv.Atoi(ks)
	n, nerr := strconv.Atoi(ns)
	return part{k, n}, kerr == nil && nerr == nil && k >= 1 && k <= n
}
